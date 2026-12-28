// Package processor defines the unified interface and shared types
//
// The aim of paybox is simple, write your payment logic once against this interface,
// and swap providers (Stripe, PayPal, Square, Paystack) without changing
// your application code.
package processor

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// PaymentStatus represents the current state of a payment.
type PaymentStatus string

const (
	StatusPending        PaymentStatus = "pending"
	StatusSucceeded      PaymentStatus = "succeeded"
	StatusFailed         PaymentStatus = "failed"
	StatusCanceled       PaymentStatus = "canceled"
	StatusRequiresAction PaymentStatus = "requires_action" //some Provider needs user action (e.g. PayPal redirect)
	StatusRefunded       PaymentStatus = "refunded"
)

// Payment represents a payment across any provider.
type Payment struct {
	ID            string            // Normalized ID (same as ProviderID for most providers)
	ProviderID    string            // Original ID from the payment provider
	Provider      string            // Provider name: "stripe", "paypal", "square", "paystack"
	Amount        int64             // Amount in smallest currency unit (cents for USD, kobo for NGN)
	Currency      string            // ISO 4217 currency code, lowercase (e.g. "usd", "eur", "ngn")
	Status        PaymentStatus     // Current payment status
	Description   string            // Payment description
	CustomerEmail string            // Customer's email if provided
	RedirectURL   string            // URL to redirect user to (for PayPal, Paystack, 3DS, etc.)
	ClientSecret  string            // Client secret for frontend confirmation (Stripe)
	CreatedAt     time.Time         // When the payment was created
	Metadata      map[string]string // Arbitrary key-value pairs
}

// Refund represents a refund on a payment.
type Refund struct {
	ID        string    // Provider's refund ID
	PaymentID string    // ID of the original payment
	Provider  string    // Provider name
	Amount    int64     // Refund amount in smallest currency unit
	Currency  string    // ISO 4217 currency code
	Status    string    // Provider-specific refund status
	Reason    string    // Reason for the refund
	CreatedAt time.Time // When the refund was created
}

// WebhookEvent represents a parsed and verified webhook event from a provider.
type WebhookEvent struct {
	ID       string                 // Provider's event ID
	Type     string                 // Normalized event type (e.g. "payment.succeeded")
	Provider string                 // Provider name
	Data     map[string]interface{} // Raw event data
}

// CreatePaymentRequest contains everything needed to create a payment.
type CreatePaymentRequest struct {
	Amount        int64             // Required: amount in smallest currency unit
	Currency      string            // Required: ISO 4217 code (e.g. "usd")
	Description   string            // Optional: description shown to customer
	CustomerEmail string            // Optional: email for receipts
	PaymentMethod string            // Optional: provider-specific payment method/token
	ReturnURL     string            // Optional: for redirect-based flows (PayPal, Paystack)
	Metadata      map[string]string // Optional: arbitrary key-value pairs
}

// RefundRequest contains everything needed to process a refund.
type RefundRequest struct {
	PaymentID string // Required: ID of the payment to refund
	Amount    int64  // Optional: amount to refund (0 = full refund)
	Reason    string // Optional: reason for the refund
}

// PaymentProcessor is the unified interface that every payment provider implements.
type PaymentProcessor interface {
	// CreatePayment initiates a new payment/charge.
	// Returns a Payment with at least an ID and Status.
	// For redirect-based providers (PayPal, Paystack), check Payment.RedirectURL.
	CreatePayment(ctx context.Context, req CreatePaymentRequest) (*Payment, error)

	// GetPayment retrieves the current state of a payment by its ID.
	GetPayment(ctx context.Context, paymentID string) (*Payment, error)

	// RefundPayment processes a full or partial refund.
	// Set RefundRequest.Amount to 0 for a full refund.
	RefundPayment(ctx context.Context, req RefundRequest) (*Refund, error)

	// VerifyWebhook verifies a webhook payload's authenticity and parses it.
	//
	// Pass the raw request body as payload and the incoming request headers
	// (r.Header) as headers. Each provider reads the header(s) it needs:
	//   - Stripe:   Stripe-Signature
	//   - Paystack: X-Paystack-Signature
	//   - Square:   X-Square-Hmacsha256-Signature (+ configured notification URL)
	//   - PayPal:   the Paypal-Transmission-* / Paypal-Cert-Url / Paypal-Auth-Algo
	//               headers, verified against PayPal's REST API.
	VerifyWebhook(payload []byte, headers http.Header) (*WebhookEvent, error)

	// ProviderName returns the name of this provider (e.g. "stripe", "paypal").
	ProviderName() string
}

// Shared Errors that providers can return for common failure cases.
var (
	ErrPaymentNotFound = errors.New("paybox: payment not found")
	ErrInvalidAmount   = errors.New("paybox: amount must be greater than zero")
	ErrInvalidCurrency = errors.New("paybox: invalid or missing currency code")
	ErrRefundExceeded  = errors.New("paybox: refund amount exceeds original payment")
	ErrNotSupported    = errors.New("paybox: operation not supported by this provider")
	ErrAuthentication  = errors.New("paybox: authentication failed, check your API keys")
	ErrRateLimited     = errors.New("paybox: rate limited by provider, try again later")
	ErrWebhookInvalid  = errors.New("paybox: webhook signature verification failed")
)
