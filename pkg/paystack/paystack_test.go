package paystack

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"net/http"
	"testing"

	"github.com/ProfSaz/Paybox/pkg/processor"
)

// --- Validation Tests (no API key needed) ---

func TestCreatePayment_ZeroAmount(t *testing.T) {
	c := New("sk_test_fake")
	_, err := c.CreatePayment(context.Background(), processor.CreatePaymentRequest{
		Amount:        0,
		Currency:      "NGN",
		CustomerEmail: "test@example.com",
	})
	if err != processor.ErrInvalidAmount {
		t.Errorf("expected ErrInvalidAmount, got %v", err)
	}
}

func TestCreatePayment_NegativeAmount(t *testing.T) {
	c := New("sk_test_fake")
	_, err := c.CreatePayment(context.Background(), processor.CreatePaymentRequest{
		Amount:        -100,
		Currency:      "NGN",
		CustomerEmail: "test@example.com",
	})
	if err != processor.ErrInvalidAmount {
		t.Errorf("expected ErrInvalidAmount, got %v", err)
	}
}

func TestCreatePayment_MissingCurrency(t *testing.T) {
	c := New("sk_test_fake")
	_, err := c.CreatePayment(context.Background(), processor.CreatePaymentRequest{
		Amount:        5000,
		CustomerEmail: "test@example.com",
	})
	if err != processor.ErrInvalidCurrency {
		t.Errorf("expected ErrInvalidCurrency, got %v", err)
	}
}

func TestCreatePayment_MissingEmail(t *testing.T) {
	c := New("sk_test_fake")
	_, err := c.CreatePayment(context.Background(), processor.CreatePaymentRequest{
		Amount:   5000,
		Currency: "NGN",
	})
	if err == nil {
		t.Error("expected error for missing email")
	}
}

func TestGetPayment_EmptyID(t *testing.T) {
	c := New("sk_test_fake")
	_, err := c.GetPayment(context.Background(), "")
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}
}

func TestRefundPayment_EmptyPaymentID(t *testing.T) {
	c := New("sk_test_fake")
	_, err := c.RefundPayment(context.Background(), processor.RefundRequest{})
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}
}

func TestProviderName(t *testing.T) {
	c := New("sk_test_fake")
	if c.ProviderName() != "paystack" {
		t.Errorf("expected 'paystack', got '%s'", c.ProviderName())
	}
}

// --- Status Mapping Tests ---

func TestMapStatus(t *testing.T) {
	tests := []struct {
		paystackStatus string
		expected       processor.PaymentStatus
	}{
		{"success", processor.StatusSucceeded},
		{"failed", processor.StatusFailed},
		{"abandoned", processor.StatusCanceled},
		{"reversed", processor.StatusRefunded},
		{"pending", processor.StatusPending},
		{"unknown_status", processor.StatusPending},
	}

	for _, tt := range tests {
		t.Run(tt.paystackStatus, func(t *testing.T) {
			got := mapStatus(tt.paystackStatus)
			if got != tt.expected {
				t.Errorf("mapStatus(%q) = %q, want %q", tt.paystackStatus, got, tt.expected)
			}
		})
	}
}

// --- Error Classification Tests ---

func TestClassifyError_NotFound(t *testing.T) {
	err := classifyError("test", &apiError{StatusCode: 404, Body: "not found"})
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}
}

func TestClassifyError_Unauthorized(t *testing.T) {
	err := classifyError("test", &apiError{StatusCode: 401, Body: "unauthorized"})
	if err != processor.ErrAuthentication {
		t.Errorf("expected ErrAuthentication, got %v", err)
	}
}

func TestClassifyError_RateLimited(t *testing.T) {
	err := classifyError("test", &apiError{StatusCode: 429, Body: "too many requests"})
	if err != processor.ErrRateLimited {
		t.Errorf("expected ErrRateLimited, got %v", err)
	}
}

func TestClassifyError_BadRequestAmount(t *testing.T) {
	err := classifyError("test", &apiError{StatusCode: 400, Body: "invalid amount"})
	if err != processor.ErrInvalidAmount {
		t.Errorf("expected ErrInvalidAmount, got %v", err)
	}
}

// --- Transaction Mapping Tests ---

func TestMapTransaction(t *testing.T) {
	data := map[string]interface{}{
		"id":               float64(123456),
		"reference":        "ref_abc123",
		"amount":           float64(500000),
		"currency":         "NGN",
		"status":           "success",
		"channel":          "card",
		"gateway_response": "Successful",
		"customer": map[string]interface{}{
			"email": "customer@example.com",
		},
		"paid_at": "2025-01-15T10:30:00Z",
	}

	p := mapTransaction(data)

	if p.ID != "ref_abc123" {
		t.Errorf("expected ID 'ref_abc123', got '%s'", p.ID)
	}
	if p.Amount != 500000 {
		t.Errorf("expected Amount 500000, got %d", p.Amount)
	}
	if p.Currency != "NGN" {
		t.Errorf("expected Currency 'NGN', got '%s'", p.Currency)
	}
	if p.Status != processor.StatusSucceeded {
		t.Errorf("expected StatusSucceeded, got '%s'", p.Status)
	}
	if p.CustomerEmail != "customer@example.com" {
		t.Errorf("expected email 'customer@example.com', got '%s'", p.CustomerEmail)
	}
	if p.Provider != "paystack" {
		t.Errorf("expected provider 'paystack', got '%s'", p.Provider)
	}
	if p.Metadata["channel"] != "card" {
		t.Errorf("expected channel 'card', got '%s'", p.Metadata["channel"])
	}
	if p.Metadata["transaction_id"] != "123456" {
		t.Errorf("expected transaction_id '123456', got '%s'", p.Metadata["transaction_id"])
	}
}

func TestMapTransaction_Nil(t *testing.T) {
	p := mapTransaction(nil)
	if p.Provider != "paystack" {
		t.Errorf("expected provider 'paystack', got '%s'", p.Provider)
	}
}

// --- Webhook Verification Tests ---

func TestVerifyWebhook_ValidSignature(t *testing.T) {
	secretKey := "sk_test_webhook_secret"
	c := New(secretKey)

	payload := []byte(`{"event":"charge.success","data":{"id":123,"reference":"ref_123"}}`)

	// Generate valid HMAC SHA512 signature
	mac := hmac.New(sha512.New, []byte(secretKey))
	mac.Write(payload)
	signature := hex.EncodeToString(mac.Sum(nil))

	headers := http.Header{}
	headers.Set("X-Paystack-Signature", signature)

	event, err := c.VerifyWebhook(payload, headers)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if event.Type != "charge.success" {
		t.Errorf("expected type 'charge.success', got '%s'", event.Type)
	}
	if event.ID != "ref_123" {
		t.Errorf("expected id 'ref_123' from data.reference, got '%s'", event.ID)
	}
	if event.Provider != "paystack" {
		t.Errorf("expected provider 'paystack', got '%s'", event.Provider)
	}
}

func TestVerifyWebhook_InvalidSignature(t *testing.T) {
	c := New("sk_test_webhook_secret")
	payload := []byte(`{"event":"charge.success"}`)
	headers := http.Header{}
	headers.Set("X-Paystack-Signature", "invalid_signature_here")
	_, err := c.VerifyWebhook(payload, headers)
	if err != processor.ErrWebhookInvalid {
		t.Errorf("expected ErrWebhookInvalid, got %v", err)
	}
}

// --- Refund Mapping Tests ---

func TestMapRefund(t *testing.T) {
	data := map[string]interface{}{
		"id":            float64(789),
		"amount":        float64(250000),
		"currency":      "NGN",
		"status":        "processed",
		"customer_note": "Product not as described",
	}

	r := mapRefund(data, "ref_original")

	if r.ID != "789" {
		t.Errorf("expected ID '789', got '%s'", r.ID)
	}
	if r.PaymentID != "ref_original" {
		t.Errorf("expected PaymentID 'ref_original', got '%s'", r.PaymentID)
	}
	if r.Amount != 250000 {
		t.Errorf("expected Amount 250000, got %d", r.Amount)
	}
	if r.Currency != "NGN" {
		t.Errorf("expected Currency 'NGN', got '%s'", r.Currency)
	}
	if r.Status != "processed" {
		t.Errorf("expected Status 'processed', got '%s'", r.Status)
	}
	if r.Reason != "Product not as described" {
		t.Errorf("expected Reason 'Product not as described', got '%s'", r.Reason)
	}
}

// --- Interface Compliance ---

func TestInterfaceCompliance(t *testing.T) {
	var _ processor.PaymentProcessor = (*Client)(nil)
}
