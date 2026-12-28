package stripe

// Package stripe implements the processor.PaymentProcessor interface
// using the Stripe API via the official stripe-go SDK (v84).
//
// This uses Stripe PaymentIntents, which is Stripe's recommended
// approach for accepting payments.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/ProfSaz/Paybox/pkg/processor"

	gostripe "github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/paymentintent"
	"github.com/stripe/stripe-go/v84/refund"
	"github.com/stripe/stripe-go/v84/webhook"
)

// Compile-time check: Client must implement PaymentProcessor.
var _ processor.PaymentProcessor = (*Client)(nil)

// Client is the Stripe implementation of processor.PaymentProcessor.
type Client struct {
	apiKey        string
	webhookSecret string
}

// Config holds optional settings for the Stripe client.
type Config struct {
	// WebhookSecret is the signing secret from your Stripe webhook endpoint.
	// Found in: Dashboard → Developers → Webhooks → Signing secret
	// Or from the Stripe CLI: stripe listen --print-secret
	WebhookSecret string
}

// New creates a new Stripe payment processor.
//
// apiKey is your Stripe secret key:
//   - Test mode: starts with "sk_test_"
//   - Live mode: starts with "sk_live_" (DO NOT use in development)
func New(apiKey string, opts ...Config) *Client {
	gostripe.Key = apiKey

	c := &Client{
		apiKey: apiKey,
	}
	if len(opts) > 0 {
		c.webhookSecret = opts[0].WebhookSecret
	}
	return c
}

// ProviderName returns "stripe".
func (c *Client) ProviderName() string {
	return "stripe"
}

// CreatePayment creates a Stripe PaymentIntent.
//
// If PaymentMethod is provided in the request, the payment will be
// confirmed immediately (useful for server-to-server or testing).
// Otherwise, it returns a PaymentIntent with a ClientSecret that
// your frontend can use with Stripe.js to complete the payment.
//
// For testing, use Stripe's built-in test payment methods:
//   - "pm_card_visa"           → succeeds
//   - "pm_card_chargeDeclined" → fails
func (c *Client) CreatePayment(ctx context.Context, req processor.CreatePaymentRequest) (*processor.Payment, error) {
	if req.Amount <= 0 {
		return nil, processor.ErrInvalidAmount
	}
	if req.Currency == "" {
		return nil, processor.ErrInvalidCurrency
	}

	params := &gostripe.PaymentIntentParams{
		Amount:   gostripe.Int64(req.Amount),
		Currency: gostripe.String(req.Currency),
	}

	if req.Description != "" {
		params.Description = gostripe.String(req.Description)
	}

	if req.CustomerEmail != "" {
		params.ReceiptEmail = gostripe.String(req.CustomerEmail)
	}

	// If a payment method is provided, attach it and confirm in one step.
	// This is the typical flow for server-side testing or saved cards.
	if req.PaymentMethod != "" {
		params.PaymentMethod = gostripe.String(req.PaymentMethod)
		params.Confirm = gostripe.Bool(true)
		params.AutomaticPaymentMethods = &gostripe.PaymentIntentAutomaticPaymentMethodsParams{
			Enabled:        gostripe.Bool(true),
			AllowRedirects: gostripe.String("never"),
		}
	} else {
		// No payment method yet — frontend will handle it with the ClientSecret.
		params.AutomaticPaymentMethods = &gostripe.PaymentIntentAutomaticPaymentMethodsParams{
			Enabled: gostripe.Bool(true),
		}
	}

	// Set return URL for redirect-based payment methods
	if req.ReturnURL != "" {
		params.ReturnURL = gostripe.String(req.ReturnURL)
	}

	// Pass through metadata
	if len(req.Metadata) > 0 {
		params.Metadata = make(map[string]string)
		for k, v := range req.Metadata {
			params.Metadata[k] = v
		}
	}

	pi, err := paymentintent.New(params)
	if err != nil {
		return nil, classifyError("create payment", err)
	}

	return mapPaymentIntent(pi), nil
}

// GetPayment retrieves a Stripe PaymentIntent by its ID (pi_...).
func (c *Client) GetPayment(ctx context.Context, paymentID string) (*processor.Payment, error) {
	if paymentID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	pi, err := paymentintent.Get(paymentID, nil)
	if err != nil {
		return nil, classifyError("get payment", err)
	}

	return mapPaymentIntent(pi), nil
}

// RefundPayment processes a full or partial refund on a PaymentIntent.
//
// Set RefundRequest.Amount to 0 for a full refund.
// Stripe supports partial refunds — you can refund any amount up to
// the original charge minus any previous refunds.
//
// Valid reasons: "duplicate", "fraudulent", "requested_by_customer"
func (c *Client) RefundPayment(ctx context.Context, req processor.RefundRequest) (*processor.Refund, error) {
	if req.PaymentID == "" {
		return nil, processor.ErrPaymentNotFound
	}

	params := &gostripe.RefundParams{
		PaymentIntent: gostripe.String(req.PaymentID),
	}

	// Amount of 0 means full refund — Stripe handles this by default
	// when Amount is not set on the params.
	if req.Amount > 0 {
		params.Amount = gostripe.Int64(req.Amount)
	}

	if req.Reason != "" {
		params.Reason = gostripe.String(req.Reason)
	}

	r, err := refund.New(params)
	if err != nil {
		return nil, classifyError("refund payment", err)
	}

	return &processor.Refund{
		ID:        r.ID,
		PaymentID: req.PaymentID,
		Provider:  "stripe",
		Amount:    r.Amount,
		Currency:  string(r.Currency),
		Status:    string(r.Status),
		Reason:    req.Reason,
		CreatedAt: time.Unix(r.Created, 0),
	}, nil
}

// VerifyWebhook verifies a Stripe webhook signature and parses the event.
//
// Usage in an HTTP handler:
//
//	body, _ := io.ReadAll(r.Body)
//	event, err := proc.VerifyWebhook(body, r.Header)
//
// Stripe sends events in the API version set on the account or endpoint, which
// can differ from the version of the SDK used here. Those events are accepted,
// so read Data["raw"] if you depend on fields that changed between versions.
func (c *Client) VerifyWebhook(payload []byte, headers http.Header) (*processor.WebhookEvent, error) {
	if c.webhookSecret == "" {
		return nil, fmt.Errorf("stripe: webhook secret not configured — pass it via stripe.Config{WebhookSecret: ...}")
	}

	signature := headers.Get("Stripe-Signature")
	event, err := webhook.ConstructEventWithOptions(payload, signature, c.webhookSecret,
		webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true})
	if err != nil {
		return nil, processor.ErrWebhookInvalid
	}

	return &processor.WebhookEvent{
		ID:       event.ID,
		Type:     string(event.Type),
		Provider: "stripe",
		Data: map[string]interface{}{
			"object": event.Data.Object,
			"raw":    string(event.Data.Raw),
		},
	}, nil
}

// --- Helper functions ---

// mapPaymentIntent converts a Stripe PaymentIntent to our unified Payment type.
func mapPaymentIntent(pi *gostripe.PaymentIntent) *processor.Payment {
	p := &processor.Payment{
		ID:           pi.ID,
		ProviderID:   pi.ID,
		Provider:     "stripe",
		Amount:       pi.Amount,
		Currency:     string(pi.Currency),
		Status:       mapStatus(pi.Status),
		ClientSecret: pi.ClientSecret,
		CreatedAt:    time.Unix(pi.Created, 0),
		Metadata:     pi.Metadata,
	}

	p.Description = pi.Description

	p.CustomerEmail = pi.ReceiptEmail

	return p
}

// mapStatus converts Stripe's PaymentIntent status to our unified PaymentStatus.
func mapStatus(status gostripe.PaymentIntentStatus) processor.PaymentStatus {
	switch status {
	case gostripe.PaymentIntentStatusSucceeded:
		return processor.StatusSucceeded
	case gostripe.PaymentIntentStatusCanceled:
		return processor.StatusCanceled
	case gostripe.PaymentIntentStatusProcessing:
		return processor.StatusPending
	case gostripe.PaymentIntentStatusRequiresAction,
		gostripe.PaymentIntentStatusRequiresConfirmation,
		gostripe.PaymentIntentStatusRequiresPaymentMethod:
		return processor.StatusRequiresAction
	default:
		return processor.StatusPending
	}
}

// classifyError wraps Stripe errors into our shared error types where possible.
func classifyError(op string, err error) error {
	if stripeErr, ok := err.(*gostripe.Error); ok {
		switch stripeErr.Code {
		case gostripe.ErrorCodeResourceMissing:
			return processor.ErrPaymentNotFound
		case gostripe.ErrorCodeRateLimit:
			return processor.ErrRateLimited
		case gostripe.ErrorCodeAuthenticationRequired:
			return processor.ErrAuthentication
		}

		// Check HTTP status for auth errors
		if stripeErr.HTTPStatusCode == 401 {
			return processor.ErrAuthentication
		}
		if stripeErr.HTTPStatusCode == 429 {
			return processor.ErrRateLimited
		}

		return fmt.Errorf("stripe %s: %s", op, stripeErr.Msg)
	}

	return fmt.Errorf("stripe %s: %w", op, err)
}
