package square

import (
	"context"
	"net/http"
	"testing"

	"github.com/ProfSaz/Paybox/pkg/processor"
)

func TestProviderName(t *testing.T) {
	c := New("fake_token", "fake_location")
	if c.ProviderName() != "square" {
		t.Errorf("expected 'square', got '%s'", c.ProviderName())
	}
}

func TestCreatePaymentValidation(t *testing.T) {
	c := New("fake_token", "fake_location")
	ctx := context.Background()

	tests := []struct {
		name    string
		req     processor.CreatePaymentRequest
		wantErr error
	}{
		{
			name:    "zero amount",
			req:     processor.CreatePaymentRequest{Amount: 0, Currency: "USD"},
			wantErr: processor.ErrInvalidAmount,
		},
		{
			name:    "negative amount",
			req:     processor.CreatePaymentRequest{Amount: -100, Currency: "USD"},
			wantErr: processor.ErrInvalidAmount,
		},
		{
			name:    "missing currency",
			req:     processor.CreatePaymentRequest{Amount: 1000, Currency: ""},
			wantErr: processor.ErrInvalidCurrency,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.CreatePayment(ctx, tt.req)
			if err != tt.wantErr {
				t.Errorf("expected error %v, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestCreatePaymentNoMethod(t *testing.T) {
	c := New("fake_token", "fake_location")
	ctx := context.Background()

	// Without a payment method, Square should return requires_action
	payment, err := c.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:   1500,
		Currency: "USD",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if payment.Status != processor.StatusRequiresAction {
		t.Errorf("expected status 'requires_action', got '%s'", payment.Status)
	}
	if payment.Amount != 1500 {
		t.Errorf("expected amount 1500, got %d", payment.Amount)
	}
}

func TestGetPaymentValidation(t *testing.T) {
	c := New("fake_token", "fake_location")
	ctx := context.Background()

	_, err := c.GetPayment(ctx, "")
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}
}

func TestRefundPaymentValidation(t *testing.T) {
	c := New("fake_token", "fake_location")
	ctx := context.Background()

	_, err := c.RefundPayment(ctx, processor.RefundRequest{PaymentID: ""})
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}
}

func TestMapStatus(t *testing.T) {
	tests := []struct {
		square   string
		expected processor.PaymentStatus
	}{
		{"COMPLETED", processor.StatusSucceeded},
		{"APPROVED", processor.StatusPending},
		{"PENDING", processor.StatusPending},
		{"CANCELED", processor.StatusCanceled},
		{"FAILED", processor.StatusFailed},
		{"UNKNOWN", processor.StatusPending},
	}

	for _, tt := range tests {
		t.Run(tt.square, func(t *testing.T) {
			got := mapStatus(tt.square)
			if got != tt.expected {
				t.Errorf("mapStatus(%q) = %q, want %q", tt.square, got, tt.expected)
			}
		})
	}
}

func TestMapCurrency(t *testing.T) {
	// Valid currencies
	validCodes := []string{"USD", "usd", "EUR", "eur", "GBP", "gbp", "CAD", "cad", "JPY", "jpy"}
	for _, code := range validCodes {
		t.Run(code, func(t *testing.T) {
			_, err := mapCurrency(code)
			if err != nil {
				t.Errorf("mapCurrency(%q) returned error: %v", code, err)
			}
		})
	}

	// Invalid currency
	_, err := mapCurrency("FAKE")
	if err == nil {
		t.Error("expected error for unsupported currency, got nil")
	}
}

func TestVerifyWebhookNoKey(t *testing.T) {
	c := New("fake_token", "fake_location") // No webhook key configured
	_, err := c.VerifyWebhook([]byte("test"), http.Header{})
	if err == nil {
		t.Error("expected error when webhook key not configured")
	}
}
