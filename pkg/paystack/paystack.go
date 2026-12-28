// Package paystack implements the processor.PaymentProcessor interface
// using Paystack's REST API via raw HTTP.
//
// Paystack (acquired by Stripe) is an African payment processor supporting
// cards, bank transfers, USSD, and mobile money in Nigeria, Ghana, South Africa, and Kenya.
//
// No official Go SDK i used net/http directly (like our PayPal provider).
//
// Paystack's flow:
//  1. Initialize Transaction → get authorization_url
//  2. Redirect customer to authorization_url (Paystack's hosted checkout)
//  3. Customer pays using test card / bank transfer / USSD / mobile money
//  4. Customer is redirected back to your callback_url
//  5. Verify Transaction to confirm payment status
//  6. Refund via the Refund API
//
// For API-only testing:
//   - Initialize transaction → get authorization_url
//   - Open the URL in a browser, use test card: 4084 0840 8408 4081, expiry: any future date, CVV: 408, OTP: 123456
//   - Verify the transaction via API
//   - Refund via API
//
// Amounts are in the smallest currency unit (kobo for NGN, pesewas for GHS, cents for ZAR/USD).
//
// Usage:
//
//	proc := paystack.New("sk_test_your_key")
//	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
//	    Amount:        500000, // ₦5,000.00 in kobo
//	    Currency:      "NGN",
//	    CustomerEmail: "customer@example.com",
//	})
//	// payment.Status == "requires_action"
//	// payment.RedirectURL == "https://checkout.paystack.com/..."
package paystack

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ProfSaz/Paybox/pkg/processor"
)

// Compile-time check: Client must implement PaymentProcessor.
var _ processor.PaymentProcessor = (*Client)(nil)

const baseURL = "https://api.paystack.co"

// Client is the Paystack implementation of processor.PaymentProcessor.
type Client struct {
	secretKey  string
	httpClient *http.Client
}

// New creates a new Paystack payment processor.
//
// secretKey: Your Paystack secret key (sk_test_... for test, sk_live_... for live).
// Get from: https://dashboard.paystack.com/#/settings/developers
func New(secretKey string, httpClient ...*http.Client) *Client {
	hc := &http.Client{Timeout: 30 * time.Second}
	if len(httpClient) > 0 && httpClient[0] != nil {
		hc = httpClient[0]
	}
	return &Client{
		secretKey:  secretKey,
		httpClient: hc,
	}
}

// ProviderName returns "paystack".
func (c *Client) ProviderName() string {
	return "paystack"
}

// CreatePayment initializes a Paystack transaction.
//
// Returns status "requires_action" with a RedirectURL pointing to
// Paystack's hosted checkout where the customer completes payment.
//
// Required fields: Amount, Currency, CustomerEmail.
// CustomerEmail is required by Paystack for every transaction.
//
// After the customer pays, call VerifyTransaction(reference) to confirm.
func (c *Client) CreatePayment(ctx context.Context, req processor.CreatePaymentRequest) (*processor.Payment, error) {
	if req.Amount <= 0 {
		return nil, processor.ErrInvalidAmount
	}
	if req.Currency == "" {
		return nil, processor.ErrInvalidCurrency
	}
	if req.CustomerEmail == "" {
		return nil, fmt.Errorf("paystack: customer email is required")
	}

	body := map[string]interface{}{
		"amount":   req.Amount,
		"email":    req.CustomerEmail,
		"currency": strings.ToUpper(req.Currency),
	}

	if req.ReturnURL != "" {
		body["callback_url"] = req.ReturnURL
	}

	if req.Metadata != nil {
		if ref, ok := req.Metadata["reference"]; ok {
			body["reference"] = ref
		}
		// Paystack supports a metadata object
		meta := map[string]interface{}{}
		for k, v := range req.Metadata {
			if k != "reference" {
				meta[k] = v
			}
		}
		if len(meta) > 0 {
			body["metadata"] = meta
		}
	}

	// Paystack supports restricting payment channels
	// e.g. ["card", "bank", "ussd", "mobile_money"]
	if req.Metadata != nil {
		if channels, ok := req.Metadata["channels"]; ok {
			body["channels"] = strings.Split(channels, ",")
		}
	}

	var result paystackResponse
	err := c.doRequest(ctx, "POST", "/transaction/initialize", body, &result)
	if err != nil {
		return nil, classifyError("initialize transaction", err)
	}

	if !result.Status {
		return nil, fmt.Errorf("paystack: %s", result.Message)
	}

	data, _ := result.Data.(map[string]interface{})

	p := &processor.Payment{
		Provider:      "paystack",
		Amount:        req.Amount,
		Currency:      strings.ToUpper(req.Currency),
		Status:        processor.StatusRequiresAction,
		Description:   req.Description,
		CustomerEmail: req.CustomerEmail,
		CreatedAt:     time.Now(),
		Metadata:      make(map[string]string),
	}

	if data != nil {
		if ref, ok := data["reference"].(string); ok {
			p.ID = ref
			p.ProviderID = ref
			p.Metadata["reference"] = ref
		}
		if authURL, ok := data["authorization_url"].(string); ok {
			p.RedirectURL = authURL
		}
		if accessCode, ok := data["access_code"].(string); ok {
			p.Metadata["access_code"] = accessCode
		}
	}

	return p, nil
}

// GetPayment verifies a Paystack transaction by its reference.
//
// This is Paystack's way of checking payment status. After the customer
// completes payment on the checkout page, call this with the reference
// to confirm the transaction succeeded.
func (c *Client) GetPayment(ctx context.Context, paymentID string) (*processor.Payment, error) {
	if paymentID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	var result paystackResponse
	err := c.doRequest(ctx, "GET", "/transaction/verify/"+paymentID, nil, &result)
	if err != nil {
		return nil, classifyError("verify transaction", err)
	}

	if !result.Status {
		return nil, fmt.Errorf("paystack: %s", result.Message)
	}

	data, _ := result.Data.(map[string]interface{})
	return mapTransaction(data), nil
}

// VerifyTransaction is an alias for GetPayment — named to match Paystack's terminology.
func (c *Client) VerifyTransaction(ctx context.Context, reference string) (*processor.Payment, error) {
	return c.GetPayment(ctx, reference)
}

// RefundPayment creates a refund for a Paystack transaction.
//
// PaymentID should be the transaction reference or transaction ID.
// Set Amount to 0 for a full refund.
func (c *Client) RefundPayment(ctx context.Context, req processor.RefundRequest) (*processor.Refund, error) {
	if req.PaymentID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	body := map[string]interface{}{
		"transaction": req.PaymentID,
	}

	if req.Amount > 0 {
		body["amount"] = req.Amount
	}

	if req.Reason != "" {
		body["customer_note"] = req.Reason
		body["merchant_note"] = req.Reason
	}

	var result paystackResponse
	err := c.doRequest(ctx, "POST", "/refund", body, &result)
	if err != nil {
		return nil, classifyError("create refund", err)
	}

	if !result.Status {
		return nil, fmt.Errorf("paystack: %s", result.Message)
	}

	data, _ := result.Data.(map[string]interface{})
	return mapRefund(data, req.PaymentID), nil
}

// VerifyWebhook verifies a Paystack webhook signature.
//
// Paystack signs webhooks with HMAC SHA512 using your secret key.
// Pass the raw request body as payload and the x-paystack-signature header as signature.
func (c *Client) VerifyWebhook(payload []byte, headers http.Header) (*processor.WebhookEvent, error) {
	if c.secretKey == "" {
		return nil, fmt.Errorf("paystack: secret key not configured")
	}

	signature := headers.Get("X-Paystack-Signature")

	// Paystack uses HMAC SHA512
	mac := hmac.New(sha512.New, []byte(c.secretKey))
	mac.Write(payload)
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(expectedSig), []byte(signature)) {
		return nil, processor.ErrWebhookInvalid
	}

	var event map[string]interface{}
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, fmt.Errorf("paystack: failed to parse webhook: %w", err)
	}

	eventType, _ := event["event"].(string)

	// Paystack payloads carry no top-level event ID; use the transaction
	// reference from the nested data object when present.
	var eventID string
	if data, ok := event["data"].(map[string]interface{}); ok {
		eventID, _ = data["reference"].(string)
	}

	return &processor.WebhookEvent{
		ID:       eventID,
		Type:     eventType,
		Provider: "paystack",
		Data:     event,
	}, nil
}

// --- HTTP Request Helper ---

type paystackResponse struct {
	Status  bool        `json:"status"`
	Message string      `json:"message"`
	Data    interface{} `json:"data"`
}

func (c *Client) doRequest(ctx context.Context, method, path string, body interface{}, result interface{}) error {
	var bodyReader io.Reader
	if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("paystack: failed to marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(jsonBody)
	}

	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, bodyReader)
	if err != nil {
		return fmt.Errorf("paystack: failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+c.secretKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("paystack: request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("paystack: failed to read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &apiError{
			StatusCode: resp.StatusCode,
			Body:       string(respBody),
		}
	}

	if result != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, result); err != nil {
			return fmt.Errorf("paystack: failed to decode response: %w", err)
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
	return fmt.Sprintf("paystack API error (HTTP %d): %s", e.StatusCode, e.Body)
}

// --- Mapping Helpers ---

func mapTransaction(data map[string]interface{}) *processor.Payment {
	if data == nil {
		return &processor.Payment{Provider: "paystack"}
	}

	p := &processor.Payment{
		Provider: "paystack",
		Metadata: make(map[string]string),
	}

	// Paystack returns numeric ID and string reference
	if id, ok := data["id"].(float64); ok {
		p.Metadata["transaction_id"] = fmt.Sprintf("%.0f", id)
	}
	if ref, ok := data["reference"].(string); ok {
		p.ID = ref
		p.ProviderID = ref
		p.Metadata["reference"] = ref
	}

	if amount, ok := data["amount"].(float64); ok {
		p.Amount = int64(amount)
	}

	if currency, ok := data["currency"].(string); ok {
		p.Currency = currency
	}

	if status, ok := data["status"].(string); ok {
		p.Status = mapStatus(status)
	}

	if email, ok := data["customer"].(map[string]interface{}); ok {
		if e, ok := email["email"].(string); ok {
			p.CustomerEmail = e
		}
	}

	if channel, ok := data["channel"].(string); ok {
		p.Metadata["channel"] = channel
	}

	if gwResp, ok := data["gateway_response"].(string); ok {
		p.Metadata["gateway_response"] = gwResp
	}

	if paidAt, ok := data["paid_at"].(string); ok {
		if t, err := time.Parse(time.RFC3339, paidAt); err == nil {
			p.CreatedAt = t
		}
	} else if createdAt, ok := data["created_at"].(string); ok {
		if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
			p.CreatedAt = t
		}
	}

	return p
}

func mapRefund(data map[string]interface{}, transactionRef string) *processor.Refund {
	if data == nil {
		return &processor.Refund{PaymentID: transactionRef, Provider: "paystack"}
	}

	r := &processor.Refund{
		PaymentID: transactionRef,
		Provider:  "paystack",
	}

	if id, ok := data["id"].(float64); ok {
		r.ID = fmt.Sprintf("%.0f", id)
	}

	if amount, ok := data["amount"].(float64); ok {
		r.Amount = int64(amount)
	}

	if currency, ok := data["currency"].(string); ok {
		r.Currency = currency
	}

	if status, ok := data["status"].(string); ok {
		r.Status = status
	}

	if reason, ok := data["customer_note"].(string); ok {
		r.Reason = reason
	}

	if createdAt, ok := data["created_at"].(string); ok {
		if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
			r.CreatedAt = t
		}
	}

	return r
}

// mapStatus converts Paystack transaction status to our unified PaymentStatus.
func mapStatus(status string) processor.PaymentStatus {
	switch status {
	case "success":
		return processor.StatusSucceeded
	case "failed":
		return processor.StatusFailed
	case "abandoned":
		return processor.StatusCanceled
	case "reversed":
		return processor.StatusRefunded
	case "pending":
		return processor.StatusPending
	default:
		return processor.StatusPending
	}
}

// classifyError wraps Paystack API errors into our shared error types.
func classifyError(op string, err error) error {
	if apiErr, ok := err.(*apiError); ok {
		switch apiErr.StatusCode {
		case http.StatusNotFound:
			return processor.ErrPaymentNotFound
		case http.StatusUnauthorized:
			return processor.ErrAuthentication
		case http.StatusTooManyRequests:
			return processor.ErrRateLimited
		case http.StatusBadRequest:
			if strings.Contains(apiErr.Body, "amount") {
				return processor.ErrInvalidAmount
			}
		}
		return fmt.Errorf("paystack %s: %w", op, err)
	}
	return fmt.Errorf("paystack %s: %w", op, err)
}
