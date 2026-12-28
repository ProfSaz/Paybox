// Package paypal implements the processor.PaymentProcessor interface
// using PayPal's REST API v2 (Orders + Payments) via raw HTTP.
//
// PayPal has no official Go SDK, so this uses net/http directly.
//
// PayPal's flow is fundamentally different from Stripe/Square:
//
//  1. Server creates an Order → gets back an approval URL
//  2. Customer is redirected to PayPal to approve the payment
//  3. Customer is redirected back to your site (return_url)
//  4. Server captures the order to complete the payment
//  5. Server can then refund captured payments
//
// For API-only testing (no browser), you can:
//   - Create orders and fetch their details
//   - Approve orders using the sandbox dashboard at sandbox.paypal.com
//   - Capture approved orders
//   - Refund captured payments
//
// Authentication: OAuth2 client credentials flow.
//   - POST /v1/oauth2/token with Basic Auth (client_id:secret)
//   - Use the returned access_token as Bearer token for all API calls
//
// Usage:
//
//	proc, err := paypal.New(paypal.Config{
//	    ClientID:     "your_sandbox_client_id",
//	    ClientSecret: "your_sandbox_secret",
//	    UseSandbox:   true,
//	})
//	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
//	    Amount:    1500, // $15.00 in cents
//	    Currency:  "USD",
//	    ReturnURL: "https://example.com/success",
//	})
//	// payment.Status == "requires_action"
//	// payment.RedirectURL == "https://www.sandbox.paypal.com/checkoutnow?token=..."
package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ProfSaz/Paybox/pkg/processor"
)

// Compile-time check: Client must implement PaymentProcessor.
var _ processor.PaymentProcessor = (*Client)(nil)

const (
	sandboxBaseURL    = "https://api-m.sandbox.paypal.com"
	productionBaseURL = "https://api-m.paypal.com"
)

// Config holds the PayPal client configuration.
type Config struct {
	// ClientID from PayPal Developer Dashboard → your app → Credentials.
	ClientID string

	// ClientSecret from PayPal Developer Dashboard → your app → Credentials.
	ClientSecret string

	// UseSandbox connects to PayPal's sandbox. Default false (production).
	UseSandbox bool

	// WebhookID is used for webhook signature verification.
	// Get it from Developer Dashboard → Webhooks after creating a webhook.
	WebhookID string

	// HTTPClient allows you to provide a custom HTTP client (e.g. for timeouts).
	// If nil, a default client with 30s timeout is used.
	HTTPClient *http.Client
}

// Client is the PayPal implementation of processor.PaymentProcessor.
type Client struct {
	config     Config
	baseURL    string
	httpClient *http.Client

	// OAuth2 token management
	mu          sync.Mutex
	accessToken string
	tokenExpiry time.Time
}

// New creates a new PayPal payment processor.
func New(cfg Config) (*Client, error) {
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, fmt.Errorf("paypal: client_id and client_secret are required")
	}

	base := productionBaseURL
	if cfg.UseSandbox {
		base = sandboxBaseURL
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	return &Client{
		config:     cfg,
		baseURL:    base,
		httpClient: httpClient,
	}, nil
}

// ProviderName returns "paypal".
func (c *Client) ProviderName() string {
	return "paypal"
}

// CreatePayment creates a PayPal Order.
//
// This always returns status "requires_action" with a RedirectURL because
// PayPal requires the customer to approve the payment on paypal.com.
//
// Flow:
//  1. Call CreatePayment → get RedirectURL
//  2. Redirect customer to RedirectURL (they log into PayPal and approve)
//  3. Customer returns to ReturnURL with ?token=ORDER_ID
//  4. Call CaptureOrder(orderID) to complete the payment
//
// For testing without a browser, approve the order at sandbox.paypal.com.
func (c *Client) CreatePayment(ctx context.Context, req processor.CreatePaymentRequest) (*processor.Payment, error) {
	if req.Amount <= 0 {
		return nil, processor.ErrInvalidAmount
	}
	if req.Currency == "" {
		return nil, processor.ErrInvalidCurrency
	}

	// PayPal expects amounts as decimal strings (e.g. "15.00"), not cents.
	amountStr := formatAmount(req.Amount, req.Currency)

	// Build the order request
	purchaseUnit := map[string]interface{}{
		"amount": map[string]interface{}{
			"currency_code": strings.ToUpper(req.Currency),
			"value":         amountStr,
		},
	}

	if req.Description != "" {
		purchaseUnit["description"] = req.Description
	}

	if req.Metadata != nil {
		if customID, ok := req.Metadata["custom_id"]; ok {
			purchaseUnit["custom_id"] = customID
		}
		if refID, ok := req.Metadata["reference_id"]; ok {
			purchaseUnit["reference_id"] = refID
		}
	}

	orderReq := map[string]interface{}{
		"intent":         "CAPTURE",
		"purchase_units": []map[string]interface{}{purchaseUnit},
	}

	// Add return/cancel URLs for the redirect flow
	returnURL := req.ReturnURL
	if returnURL == "" {
		returnURL = "https://example.com/paypal/return"
	}
	cancelURL := "https://example.com/paypal/cancel"
	if req.Metadata != nil {
		if cu, ok := req.Metadata["cancel_url"]; ok {
			cancelURL = cu
		}
	}

	orderReq["payment_source"] = map[string]interface{}{
		"paypal": map[string]interface{}{
			"experience_context": map[string]interface{}{
				"return_url": returnURL,
				"cancel_url": cancelURL,
			},
		},
	}

	var result map[string]interface{}
	err := c.doRequest(ctx, "POST", "/v2/checkout/orders", orderReq, &result)
	if err != nil {
		return nil, classifyError("create order", err)
	}

	return mapOrder(result), nil
}

// GetPayment retrieves a PayPal order by its ID.
func (c *Client) GetPayment(ctx context.Context, paymentID string) (*processor.Payment, error) {
	if paymentID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	var result map[string]interface{}
	err := c.doRequest(ctx, "GET", "/v2/checkout/orders/"+paymentID, nil, &result)
	if err != nil {
		return nil, classifyError("get order", err)
	}

	return mapOrder(result), nil
}

// CaptureOrder captures (completes) a PayPal order after buyer approval.
//
// This is PayPal-specific — after the buyer approves on paypal.com,
// you call this to actually move the money. Returns the updated Payment
// with the capture_id in Metadata.
//
// This method is not part of the PaymentProcessor interface but is
// essential for PayPal's redirect flow.
func (c *Client) CaptureOrder(ctx context.Context, orderID string) (*processor.Payment, error) {
	if orderID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	var result map[string]interface{}
	err := c.doRequest(ctx, "POST", "/v2/checkout/orders/"+orderID+"/capture", map[string]interface{}{}, &result)
	if err != nil {
		return nil, classifyError("capture order", err)
	}

	return mapOrder(result), nil
}

// RefundPayment refunds a captured PayPal payment.
//
// IMPORTANT: The PaymentID here must be a capture ID (not an order ID).
// You get the capture ID from:
//   - CaptureOrder response → payment.Metadata["capture_id"]
//   - GetPayment on a captured order → payment.Metadata["capture_id"]
//   - Or use the helper: paypal.GetCaptureID(payment)
//
// Set Amount to 0 for a full refund.
func (c *Client) RefundPayment(ctx context.Context, req processor.RefundRequest) (*processor.Refund, error) {
	if req.PaymentID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	refundReq := map[string]interface{}{}

	if req.Amount > 0 {
		// Need currency — fetch the capture to get it
		var captureResult map[string]interface{}
		err := c.doRequest(ctx, "GET", "/v2/payments/captures/"+req.PaymentID, nil, &captureResult)
		if err != nil {
			return nil, classifyError("fetch capture for refund", err)
		}

		currency := "USD"
		if amount, ok := captureResult["amount"].(map[string]interface{}); ok {
			if cc, ok := amount["currency_code"].(string); ok {
				currency = cc
			}
		}

		refundReq["amount"] = map[string]interface{}{
			"currency_code": currency,
			"value":         formatAmount(req.Amount, currency),
		}
	}

	if req.Reason != "" {
		refundReq["note_to_payer"] = req.Reason
	}

	var result map[string]interface{}
	err := c.doRequest(ctx, "POST", "/v2/payments/captures/"+req.PaymentID+"/refund", refundReq, &result)
	if err != nil {
		return nil, classifyError("refund capture", err)
	}

	return mapRefund(result, req.PaymentID), nil
}

// verifyWebhookRequest is the body sent to PayPal's
// /v1/notifications/verify-webhook-signature endpoint.
type verifyWebhookRequest struct {
	AuthAlgo         string          `json:"auth_algo"`
	CertURL          string          `json:"cert_url"`
	TransmissionID   string          `json:"transmission_id"`
	TransmissionSig  string          `json:"transmission_sig"`
	TransmissionTime string          `json:"transmission_time"`
	WebhookID        string          `json:"webhook_id"`
	WebhookEvent     json.RawMessage `json:"webhook_event"`
}

// VerifyWebhook verifies a PayPal webhook by calling PayPal's
// /v1/notifications/verify-webhook-signature endpoint.
//
// PayPal does not use a simple shared-secret HMAC. Each delivery carries a set
// of Paypal-Transmission-* headers plus a certificate URL; authenticity is
// established by asking PayPal to validate them against the configured
// WebhookID. Pass the incoming request headers (r.Header) so this can read:
//
//	Paypal-Transmission-Id, Paypal-Transmission-Time, Paypal-Transmission-Sig,
//	Paypal-Cert-Url, Paypal-Auth-Algo
func (c *Client) VerifyWebhook(payload []byte, headers http.Header) (*processor.WebhookEvent, error) {
	if c.config.WebhookID == "" {
		return nil, fmt.Errorf("paypal: webhook_id not configured — set paypal.Config{WebhookID: ...}")
	}

	transmissionID := headers.Get("Paypal-Transmission-Id")
	transmissionSig := headers.Get("Paypal-Transmission-Sig")
	certURL := headers.Get("Paypal-Cert-Url")
	if transmissionID == "" || transmissionSig == "" || certURL == "" {
		return nil, fmt.Errorf("paypal: missing required Paypal-Transmission-* webhook headers")
	}

	// PayPal expects the raw event object (not a string) under webhook_event.
	verifyReq := verifyWebhookRequest{
		AuthAlgo:         headers.Get("Paypal-Auth-Algo"),
		CertURL:          certURL,
		TransmissionID:   transmissionID,
		TransmissionSig:  transmissionSig,
		TransmissionTime: headers.Get("Paypal-Transmission-Time"),
		WebhookID:        c.config.WebhookID,
		WebhookEvent:     json.RawMessage(payload),
	}

	var verifyResp struct {
		VerificationStatus string `json:"verification_status"`
	}
	if err := c.doRequest(context.Background(), http.MethodPost,
		"/v1/notifications/verify-webhook-signature", verifyReq, &verifyResp); err != nil {
		return nil, fmt.Errorf("paypal: webhook verification request failed: %w", err)
	}
	if verifyResp.VerificationStatus != "SUCCESS" {
		return nil, processor.ErrWebhookInvalid
	}

	var event map[string]interface{}
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, fmt.Errorf("paypal: failed to parse webhook payload: %w", err)
	}

	eventType, _ := event["event_type"].(string)
	eventID, _ := event["id"].(string)

	return &processor.WebhookEvent{
		ID:       eventID,
		Type:     eventType,
		Provider: "paypal",
		Data:     event,
	}, nil
}

// GetCaptureID extracts the capture ID from a captured order Payment.
// Use this to get the ID needed for RefundPayment.
func GetCaptureID(payment *processor.Payment) string {
	if payment != nil && payment.Metadata != nil {
		if captureID, ok := payment.Metadata["capture_id"]; ok {
			return captureID
		}
	}
	return ""
}

// --- OAuth2 Token Management ---

func (c *Client) getAccessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Reuse token if still valid (with 60s buffer)
	if c.accessToken != "" && time.Now().Before(c.tokenExpiry.Add(-60*time.Second)) {
		return c.accessToken, nil
	}

	data := url.Values{}
	data.Set("grant_type", "client_credentials")

	req, err := http.NewRequestWithContext(ctx, "POST",
		c.baseURL+"/v1/oauth2/token",
		strings.NewReader(data.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("paypal: failed to create token request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(c.config.ClientID, c.config.ClientSecret)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("paypal: token request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("paypal: token request returned %d: %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		TokenType   string `json:"token_type"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return "", fmt.Errorf("paypal: failed to decode token response: %w", err)
	}

	c.accessToken = tokenResp.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)

	return c.accessToken, nil
}

// --- HTTP Request Helper ---

func (c *Client) doRequest(ctx context.Context, method, path string, body interface{}, result interface{}) error {
	token, err := c.getAccessToken(ctx)
	if err != nil {
		return err
	}

	var bodyReader io.Reader
	if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("paypal: failed to marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(jsonBody)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return fmt.Errorf("paypal: failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Prefer", "return=representation")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("paypal: request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("paypal: failed to read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &apiError{
			StatusCode: resp.StatusCode,
			Body:       string(respBody),
		}
	}

	if result != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, result); err != nil {
			return fmt.Errorf("paypal: failed to decode response: %w", err)
		}
	}

	return nil
}

// --- Error Types ---

type apiError struct {
	StatusCode int
	Body       string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("paypal API error (HTTP %d): %s", e.StatusCode, e.Body)
}

// --- Mapping Helpers ---

func mapOrder(data map[string]interface{}) *processor.Payment {
	p := &processor.Payment{
		Provider: "paypal",
		Metadata: make(map[string]string),
	}

	if id, ok := data["id"].(string); ok {
		p.ID = id
		p.ProviderID = id
	}

	if status, ok := data["status"].(string); ok {
		p.Status = mapStatus(status)
	}

	// Extract amount from purchase_units
	if units, ok := data["purchase_units"].([]interface{}); ok && len(units) > 0 {
		if unit, ok := units[0].(map[string]interface{}); ok {
			if amount, ok := unit["amount"].(map[string]interface{}); ok {
				if value, ok := amount["value"].(string); ok {
					if cc, ok := amount["currency_code"].(string); ok {
						p.Currency = cc
						p.Amount = parseAmount(value, cc)
					}
				}
			}
			if desc, ok := unit["description"].(string); ok {
				p.Description = desc
			}

			// Extract capture ID from captured order
			if payments, ok := unit["payments"].(map[string]interface{}); ok {
				if captures, ok := payments["captures"].([]interface{}); ok && len(captures) > 0 {
					if capture, ok := captures[0].(map[string]interface{}); ok {
						if captureID, ok := capture["id"].(string); ok {
							p.Metadata["capture_id"] = captureID
						}
						// A capture response has the amount here and not on the unit
						if amount, ok := capture["amount"].(map[string]interface{}); ok && p.Amount == 0 {
							value, _ := amount["value"].(string)
							p.Currency, _ = amount["currency_code"].(string)
							p.Amount = parseAmount(value, p.Currency)
						}
					}
				}
			}
		}
	}

	// Extract approval URL from HATEOAS links
	if links, ok := data["links"].([]interface{}); ok {
		for _, link := range links {
			if l, ok := link.(map[string]interface{}); ok {
				if rel, ok := l["rel"].(string); ok && rel == "payer-action" {
					if href, ok := l["href"].(string); ok {
						p.RedirectURL = href
					}
				}
			}
		}
	}

	// Extract payer email
	if payer, ok := data["payer"].(map[string]interface{}); ok {
		if email, ok := payer["email_address"].(string); ok {
			p.CustomerEmail = email
		}
	}

	if ct, ok := data["create_time"].(string); ok {
		if t, err := time.Parse(time.RFC3339, ct); err == nil {
			p.CreatedAt = t
		}
	}

	return p
}

func mapRefund(data map[string]interface{}, captureID string) *processor.Refund {
	r := &processor.Refund{
		PaymentID: captureID,
		Provider:  "paypal",
	}

	if id, ok := data["id"].(string); ok {
		r.ID = id
	}
	if status, ok := data["status"].(string); ok {
		r.Status = status
	}
	if amount, ok := data["amount"].(map[string]interface{}); ok {
		if value, ok := amount["value"].(string); ok {
			if cc, ok := amount["currency_code"].(string); ok {
				r.Currency = cc
				r.Amount = parseAmount(value, cc)
			}
		}
	}
	if ct, ok := data["create_time"].(string); ok {
		if t, err := time.Parse(time.RFC3339, ct); err == nil {
			r.CreatedAt = t
		}
	}

	return r
}

func mapStatus(status string) processor.PaymentStatus {
	switch status {
	case "COMPLETED", "CAPTURED":
		return processor.StatusSucceeded
	case "APPROVED":
		return processor.StatusRequiresAction
	case "CREATED", "PAYER_ACTION_REQUIRED":
		return processor.StatusRequiresAction
	case "VOIDED":
		return processor.StatusCanceled
	case "REFUNDED":
		return processor.StatusRefunded
	default:
		return processor.StatusPending
	}
}

func classifyError(op string, err error) error {
	if apiErr, ok := err.(*apiError); ok {
		switch apiErr.StatusCode {
		case http.StatusNotFound:
			return processor.ErrPaymentNotFound
		case http.StatusUnauthorized:
			return processor.ErrAuthentication
		case http.StatusTooManyRequests:
			return processor.ErrRateLimited
		case http.StatusUnprocessableEntity:
			if strings.Contains(apiErr.Body, "REFUND_AMOUNT_EXCEEDED") {
				return processor.ErrRefundExceeded
			}
		}
		return fmt.Errorf("paypal %s: %w", op, err)
	}
	return fmt.Errorf("paypal %s: %w", op, err)
}

// formatAmount converts minor units (cents) to a decimal string ("15.00").
// Zero-decimal currencies like JPY are not divided. Uses integer math only —
// money must never round-trip through float.
func formatAmount(amount int64, currency string) string {
	if isZeroDecimalCurrency(currency) {
		return strconv.FormatInt(amount, 10)
	}
	sign := ""
	if amount < 0 {
		sign = "-"
		amount = -amount
	}
	return fmt.Sprintf("%s%d.%02d", sign, amount/100, amount%100)
}

// parseAmount converts a decimal string ("15.00") back to minor units (cents).
// Parses by integer arithmetic on the major/minor parts to avoid float rounding.
func parseAmount(value string, currency string) int64 {
	value = strings.TrimSpace(value)
	if isZeroDecimalCurrency(currency) {
		n, _ := strconv.ParseInt(value, 10, 64)
		return n
	}

	neg := strings.HasPrefix(value, "-")
	value = strings.TrimPrefix(value, "-")

	parts := strings.SplitN(value, ".", 2)
	major, _ := strconv.ParseInt(parts[0], 10, 64)

	var minor int64
	if len(parts) == 2 {
		frac := parts[1]
		if len(frac) > 2 {
			frac = frac[:2] // truncate extra precision
		}
		for len(frac) < 2 {
			frac += "0" // pad "5" -> "50"
		}
		minor, _ = strconv.ParseInt(frac, 10, 64)
	}

	cents := major*100 + minor
	if neg {
		cents = -cents
	}
	return cents
}

// isZeroDecimalCurrency reports whether a currency has no minor unit (amounts
// are expressed in whole units, e.g. JPY).
func isZeroDecimalCurrency(currency string) bool {
	switch strings.ToUpper(currency) {
	case "JPY", "KRW", "VND", "CLP", "ISK", "XAF", "XOF", "BIF", "DJF", "GNF", "KMF", "MGA", "PYG", "RWF", "UGX", "VUV", "XPF":
		return true
	default:
		return false
	}
}
