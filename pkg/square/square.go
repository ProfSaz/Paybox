// Package square implements the processor.PaymentProcessor interface
// using the Square Payments API via the official square-go-sdk.
//
// Square's payment flow:
//   - Server-side: Use a payment token (from Web Payments SDK or sandbox test nonces)
//     to create a payment directly. Unlike Stripe, Square completes the payment immediately.
//   - Frontend: Web Payments SDK collects card details → generates a nonce (token)
//     → your server calls CreatePayment with that nonce.
//
// Sandbox test tokens:
//   - "cnon:card-nonce-ok"          → successful card payment
//   - "cnon:card-nonce-declined"    → declined card
//   - "cnon:card-nonce-already-used" → nonce already used error
//   - "CASH"                        → record a cash payment (no card needed)
//
// Usage:
//
//	proc := square.New("sandbox_access_token", "location_id",
//	    square.Config{UseSandbox: true})
//	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
//	    Amount:        1500, // $15.00 in cents
//	    Currency:      "USD",
//	    PaymentMethod: "cnon:card-nonce-ok",
//	})
package square

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/ProfSaz/Paybox/pkg/processor"

	gosquare "github.com/square/square-go-sdk"
	squareclient "github.com/square/square-go-sdk/client"
	"github.com/square/square-go-sdk/core"
	"github.com/square/square-go-sdk/option"
)

// Compile-time check: Client must implement PaymentProcessor.
var _ processor.PaymentProcessor = (*Client)(nil)

// Client is the Square implementation of processor.PaymentProcessor.
type Client struct {
	client                 *squareclient.Client
	locationID             string
	webhookSigKey          string
	webhookNotificationURL string
}

// Config holds settings for the Square client.
type Config struct {
	// UseSandbox connects to Square's sandbox environment. Default is false (production).
	UseSandbox bool

	// WebhookSignatureKey is used to verify webhook event signatures.
	// Get this from your Square Developer Dashboard → Webhooks → Signature Key.
	WebhookSignatureKey string

	// WebhookNotificationURL is the URL where Square sends webhook events.
	// Required for webhook verification.
	WebhookNotificationURL string
}

// New creates a new Square payment processor.
//
// accessToken: Your Square access token (sandbox or production).
// locationID:  Your Square location ID (find it in Developer Dashboard → Locations).
func New(accessToken, locationID string, opts ...Config) *Client {
	clientOpts := []option.RequestOption{
		option.WithToken(accessToken),
	}

	if len(opts) > 0 && opts[0].UseSandbox {
		clientOpts = append(clientOpts, option.WithBaseURL(gosquare.Environments.Sandbox))
	}

	sqClient := squareclient.NewClient(clientOpts...)

	var webhookKey, webhookURL string
	if len(opts) > 0 {
		webhookKey = opts[0].WebhookSignatureKey
		webhookURL = opts[0].WebhookNotificationURL
	}

	return &Client{
		client:                 sqClient,
		locationID:             locationID,
		webhookSigKey:          webhookKey,
		webhookNotificationURL: webhookURL,
	}
}

// ProviderName returns "square".
func (c *Client) ProviderName() string {
	return "square"
}

// CreatePayment creates a Square payment.
//
// Unlike Stripe, Square processes the payment immediately when a valid payment
// token (nonce) is provided. The payment goes straight to COMPLETED status.
//
// For sandbox testing, use these source IDs:
//   - "cnon:card-nonce-ok"        - success
//   - "cnon:card-nonce-declined"  - decline
//   - "CASH"                      - cash payment (also needs CashDetails)
//
// If no PaymentMethod is provided, this returns requires_action status,
// indicating the frontend needs to collect payment details first.
func (c *Client) CreatePayment(ctx context.Context, req processor.CreatePaymentRequest) (*processor.Payment, error) {
	if req.Amount <= 0 {
		return nil, processor.ErrInvalidAmount
	}
	if req.Currency == "" {
		return nil, processor.ErrInvalidCurrency
	}

	// If no payment method/token provided, we can't create a payment in Square
	// (Square requires a source_id). Return requires_action.
	if req.PaymentMethod == "" {
		return &processor.Payment{
			Provider:    "square",
			Amount:      req.Amount,
			Currency:    req.Currency,
			Status:      processor.StatusRequiresAction,
			Description: req.Description,
			CreatedAt:   time.Now(),
			Metadata: map[string]string{
				"info": "payment_method required, use Square Web Payments SDK to generate a token",
			},
		}, nil
	}

	// Map our currency string to Square's currency enum
	currency, err := mapCurrency(req.Currency)
	if err != nil {
		return nil, processor.ErrInvalidCurrency
	}

	// Build the CreatePayment request
	createReq := &gosquare.CreatePaymentRequest{
		SourceID:       req.PaymentMethod,
		IdempotencyKey: generateIdempotencyKey(),
		AmountMoney: &gosquare.Money{
			Amount:   gosquare.Int64(req.Amount),
			Currency: currency.Ptr(),
		},
		LocationID:   gosquare.String(c.locationID),
		Autocomplete: gosquare.Bool(true), // Capture immediately
	}

	if req.Description != "" {
		createReq.Note = gosquare.String(req.Description)
	}
	if req.CustomerEmail != "" {
		createReq.BuyerEmailAddress = gosquare.String(req.CustomerEmail)
	}
	if req.Metadata != nil {
		if refID, ok := req.Metadata["reference_id"]; ok {
			createReq.ReferenceID = gosquare.String(refID)
		}
	}

	resp, err := c.client.Payments.Create(ctx, createReq)
	if err != nil {
		return nil, classifyError("create payment", err)
	}

	return mapPayment(resp.Payment), nil
}

// GetPayment retrieves a Square payment by its ID.
func (c *Client) GetPayment(ctx context.Context, paymentID string) (*processor.Payment, error) {
	if paymentID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	resp, err := c.client.Payments.Get(ctx, &gosquare.GetPaymentsRequest{
		PaymentID: paymentID,
	})
	if err != nil {
		return nil, classifyError("get payment", err)
	}

	return mapPayment(resp.Payment), nil
}

// RefundPayment processes a full or partial refund on a Square payment.
//
// The payment must be in COMPLETED status to be refunded.
// Set RefundRequest.Amount to 0 for a full refund.
func (c *Client) RefundPayment(ctx context.Context, req processor.RefundRequest) (*processor.Refund, error) {
	if req.PaymentID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	refundReq := &gosquare.RefundPaymentRequest{
		IdempotencyKey: generateIdempotencyKey(),
		PaymentID:      gosquare.String(req.PaymentID),
	}

	// If amount is 0, we need to fetch the payment to get the full amount
	if req.Amount <= 0 {
		payment, err := c.GetPayment(ctx, req.PaymentID)
		if err != nil {
			return nil, fmt.Errorf("square: failed to fetch payment for full refund: %w", err)
		}
		currency, _ := mapCurrency(payment.Currency)
		refundReq.AmountMoney = &gosquare.Money{
			Amount:   gosquare.Int64(payment.Amount),
			Currency: currency.Ptr(),
		}
	} else {
		// For partial refund, we still need the currency.
		// Fetch the payment to get it.
		payment, err := c.GetPayment(ctx, req.PaymentID)
		if err != nil {
			return nil, fmt.Errorf("square: failed to fetch payment for refund: %w", err)
		}
		currency, _ := mapCurrency(payment.Currency)
		refundReq.AmountMoney = &gosquare.Money{
			Amount:   gosquare.Int64(req.Amount),
			Currency: currency.Ptr(),
		}
	}

	if req.Reason != "" {
		refundReq.Reason = gosquare.String(req.Reason)
	}

	resp, err := c.client.Refunds.RefundPayment(ctx, refundReq)
	if err != nil {
		return nil, classifyError("refund payment", err)
	}

	return mapRefund(resp.Refund, req.PaymentID), nil
}

// VerifyWebhook verifies a Square webhook signature.
//
// Square uses HMAC-SHA256 to sign webhooks. Pass the raw request body
// as payload and the x-square-hmacsha256-signature header as signature.
//
// You must configure WebhookSignatureKey and WebhookNotificationURL in Config —
// Square's HMAC is computed over (notificationURL + body), so verification
// cannot succeed without the exact endpoint URL Square delivers to.
func (c *Client) VerifyWebhook(payload []byte, headers http.Header) (*processor.WebhookEvent, error) {
	if c.webhookSigKey == "" {
		return nil, fmt.Errorf("square: webhook signature key not configured — set square.Config{WebhookSignatureKey: ...}")
	}
	if c.webhookNotificationURL == "" {
		return nil, fmt.Errorf("square: webhook notification URL not configured — set square.Config{WebhookNotificationURL: ...}")
	}

	signature := headers.Get("X-Square-Hmacsha256-Signature")

	// Use the SDK's built-in signature verification. Square signs
	// HMAC-SHA256(signatureKey, notificationURL + requestBody).
	err := c.client.Webhooks.VerifySignature(
		context.Background(),
		&gosquare.VerifySignatureRequest{
			RequestBody:     string(payload),
			SignatureHeader: signature,
			SignatureKey:    c.webhookSigKey,
			NotificationURL: c.webhookNotificationURL,
		},
	)
	if err != nil {
		return nil, processor.ErrWebhookInvalid
	}

	// Parse the event so callers get the real type/id, not a placeholder.
	var event map[string]interface{}
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, fmt.Errorf("square: failed to parse webhook payload: %w", err)
	}
	eventType, _ := event["type"].(string)
	eventID, _ := event["event_id"].(string)

	return &processor.WebhookEvent{
		ID:       eventID,
		Type:     eventType,
		Provider: "square",
		Data:     event,
	}, nil
}

// --- Internal helpers ---

// mapPayment converts a Square Payment object to our unified Payment type.
func mapPayment(sp *gosquare.Payment) *processor.Payment {
	if sp == nil {
		return &processor.Payment{Provider: "square"}
	}

	p := &processor.Payment{
		Provider: "square",
	}

	if sp.ID != nil {
		p.ID = *sp.ID
		p.ProviderID = *sp.ID
	}

	if sp.AmountMoney != nil {
		if sp.AmountMoney.Amount != nil {
			p.Amount = *sp.AmountMoney.Amount
		}
		if sp.AmountMoney.Currency != nil {
			p.Currency = string(*sp.AmountMoney.Currency)
		}
	}

	if sp.Status != nil {
		p.Status = mapStatus(string(*sp.Status))
	}

	if sp.Note != nil {
		p.Description = *sp.Note
	}

	if sp.BuyerEmailAddress != nil {
		p.CustomerEmail = *sp.BuyerEmailAddress
	}

	if sp.CreatedAt != nil {
		t, err := time.Parse(time.RFC3339, *sp.CreatedAt)
		if err == nil {
			p.CreatedAt = t
		}
	}

	if sp.ReferenceID != nil {
		p.Metadata = map[string]string{"reference_id": *sp.ReferenceID}
	}

	return p
}

// mapRefund converts a Square PaymentRefund to our unified Refund type.
func mapRefund(sr *gosquare.PaymentRefund, paymentID string) *processor.Refund {
	if sr == nil {
		return &processor.Refund{PaymentID: paymentID, Provider: "square"}
	}

	r := &processor.Refund{
		PaymentID: paymentID,
		Provider:  "square",
	}

	r.ID = sr.ID

	if sr.AmountMoney != nil {
		if sr.AmountMoney.Amount != nil {
			r.Amount = *sr.AmountMoney.Amount
		}
		if sr.AmountMoney.Currency != nil {
			r.Currency = string(*sr.AmountMoney.Currency)
		}
	}

	if sr.Status != nil {
		r.Status = string(*sr.Status)
	}

	if sr.Reason != nil {
		r.Reason = *sr.Reason
	}

	if sr.CreatedAt != nil {
		t, err := time.Parse(time.RFC3339, *sr.CreatedAt)
		if err == nil {
			r.CreatedAt = t
		}
	}

	return r
}

// mapStatus converts Square payment status to our unified PaymentStatus.
func mapStatus(status string) processor.PaymentStatus {
	switch status {
	case "COMPLETED":
		return processor.StatusSucceeded
	case "APPROVED":
		return processor.StatusPending // Approved but not yet completed/captured
	case "PENDING":
		return processor.StatusPending
	case "CANCELED":
		return processor.StatusCanceled
	case "FAILED":
		return processor.StatusFailed
	default:
		return processor.StatusPending
	}
}

// mapCurrency converts a string currency code to Square's Currency enum.
func mapCurrency(code string) (gosquare.Currency, error) {
	// Square expects uppercase currency codes
	switch code {
	case "USD", "usd":
		return gosquare.CurrencyUsd, nil
	case "EUR", "eur":
		return gosquare.CurrencyEur, nil
	case "GBP", "gbp":
		return gosquare.CurrencyGbp, nil
	case "CAD", "cad":
		return gosquare.CurrencyCad, nil
	case "AUD", "aud":
		return gosquare.CurrencyAud, nil
	case "JPY", "jpy":
		return gosquare.CurrencyJpy, nil
	case "INR", "inr":
		return gosquare.CurrencyInr, nil
	case "NGN", "ngn":
		return gosquare.CurrencyNgn, nil
	default:
		return gosquare.CurrencyUsd, fmt.Errorf("unsupported currency: %s", code)
	}
}

// classifyError wraps Square API errors into our shared error types.
func classifyError(op string, err error) error {
	if apiErr, ok := err.(*core.APIError); ok {
		switch apiErr.StatusCode {
		case http.StatusNotFound:
			return processor.ErrPaymentNotFound
		case http.StatusUnauthorized:
			return processor.ErrAuthentication
		case http.StatusTooManyRequests:
			return processor.ErrRateLimited
		case http.StatusBadRequest:
			// Check for specific Square error codes in the message
			errMsg := apiErr.Error()
			if containsStr(errMsg, "INVALID_CARD") || containsStr(errMsg, "CARD_DECLINED") {
				return fmt.Errorf("square %s: card declined: %w", op, err)
			}
			if containsStr(errMsg, "AMOUNT_TOO_HIGH") {
				return processor.ErrRefundExceeded
			}
		}
		return fmt.Errorf("square %s (HTTP %d): %w", op, apiErr.StatusCode, err)
	}
	return fmt.Errorf("square %s: %w", op, err)
}

// generateIdempotencyKey creates a unique key for Square API requests using tinestamp.
func generateIdempotencyKey() string {
	return fmt.Sprintf("paybox_%d", time.Now().UnixNano())
}

// containsStr checks if s contains substr (simple helper to avoid importing strings).
func containsStr(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
