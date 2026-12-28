package paypal

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/ProfSaz/Paybox/pkg/processor"
)

func TestProviderName(t *testing.T) {
	c, _ := New(Config{ClientID: "test", ClientSecret: "test", UseSandbox: true})
	if c.ProviderName() != "paypal" {
		t.Errorf("expected 'paypal', got '%s'", c.ProviderName())
	}
}

func TestNewValidation(t *testing.T) {
	_, err := New(Config{ClientID: "", ClientSecret: "test"})
	if err == nil {
		t.Error("expected error for empty client_id")
	}

	_, err = New(Config{ClientID: "test", ClientSecret: ""})
	if err == nil {
		t.Error("expected error for empty client_secret")
	}

	c, err := New(Config{ClientID: "test", ClientSecret: "test", UseSandbox: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.baseURL != sandboxBaseURL {
		t.Errorf("expected sandbox URL, got %s", c.baseURL)
	}

	c, err = New(Config{ClientID: "test", ClientSecret: "test", UseSandbox: false})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.baseURL != productionBaseURL {
		t.Errorf("expected production URL, got %s", c.baseURL)
	}
}

func TestCreatePaymentValidation(t *testing.T) {
	c, _ := New(Config{ClientID: "test", ClientSecret: "test", UseSandbox: true})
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

func TestGetPaymentValidation(t *testing.T) {
	c, _ := New(Config{ClientID: "test", ClientSecret: "test", UseSandbox: true})
	ctx := context.Background()

	_, err := c.GetPayment(ctx, "")
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}
}

func TestRefundPaymentValidation(t *testing.T) {
	c, _ := New(Config{ClientID: "test", ClientSecret: "test", UseSandbox: true})
	ctx := context.Background()

	_, err := c.RefundPayment(ctx, processor.RefundRequest{PaymentID: ""})
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}
}

func TestCaptureOrderValidation(t *testing.T) {
	c, _ := New(Config{ClientID: "test", ClientSecret: "test", UseSandbox: true})
	ctx := context.Background()

	_, err := c.CaptureOrder(ctx, "")
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}
}

func TestVerifyWebhookNoID(t *testing.T) {
	c, _ := New(Config{ClientID: "test", ClientSecret: "test", UseSandbox: true})
	_, err := c.VerifyWebhook([]byte("test"), http.Header{})
	if err == nil {
		t.Error("expected error when webhook_id not configured")
	}
}

func TestMapStatus(t *testing.T) {
	tests := []struct {
		paypal   string
		expected processor.PaymentStatus
	}{
		{"COMPLETED", processor.StatusSucceeded},
		{"CAPTURED", processor.StatusSucceeded},
		{"APPROVED", processor.StatusRequiresAction},
		{"CREATED", processor.StatusRequiresAction},
		{"PAYER_ACTION_REQUIRED", processor.StatusRequiresAction},
		{"VOIDED", processor.StatusCanceled},
		{"REFUNDED", processor.StatusRefunded},
		{"UNKNOWN", processor.StatusPending},
	}

	for _, tt := range tests {
		t.Run(tt.paypal, func(t *testing.T) {
			got := mapStatus(tt.paypal)
			if got != tt.expected {
				t.Errorf("mapStatus(%q) = %q, want %q", tt.paypal, got, tt.expected)
			}
		})
	}
}

func TestFormatAmount(t *testing.T) {
	tests := []struct {
		amount   int64
		currency string
		expected string
	}{
		{1500, "USD", "15.00"},
		{100, "usd", "1.00"},
		{1, "EUR", "0.01"},
		{999, "GBP", "9.99"},
		{1500, "JPY", "1500"}, // Zero-decimal currency
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%d_%s", tt.amount, tt.currency), func(t *testing.T) {
			got := formatAmount(tt.amount, tt.currency)
			if got != tt.expected {
				t.Errorf("formatAmount(%d, %q) = %q, want %q", tt.amount, tt.currency, got, tt.expected)
			}
		})
	}
}

func TestParseAmount(t *testing.T) {
	tests := []struct {
		value    string
		currency string
		expected int64
	}{
		{"15.00", "USD", 1500},
		{"1.00", "USD", 100},
		{"0.01", "EUR", 1},
		{"9.99", "GBP", 999},
		{"1500", "JPY", 1500},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s_%s", tt.value, tt.currency), func(t *testing.T) {
			got := parseAmount(tt.value, tt.currency)
			if got != tt.expected {
				t.Errorf("parseAmount(%q, %q) = %d, want %d", tt.value, tt.currency, got, tt.expected)
			}
		})
	}
}

func TestGetCaptureID(t *testing.T) {
	// With capture_id
	p := &processor.Payment{
		Metadata: map[string]string{"capture_id": "CAP123"},
	}
	if got := GetCaptureID(p); got != "CAP123" {
		t.Errorf("expected CAP123, got %s", got)
	}

	// Without capture_id
	p2 := &processor.Payment{Metadata: map[string]string{}}
	if got := GetCaptureID(p2); got != "" {
		t.Errorf("expected empty string, got %s", got)
	}

	// Nil payment
	if got := GetCaptureID(nil); got != "" {
		t.Errorf("expected empty string for nil payment, got %s", got)
	}
}

func TestClassifyError(t *testing.T) {
	// 404 → ErrPaymentNotFound
	err := classifyError("test", &apiError{StatusCode: 404, Body: "not found"})
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound, got %v", err)
	}

	// 401 → ErrAuthentication
	err = classifyError("test", &apiError{StatusCode: 401, Body: "unauthorized"})
	if err != processor.ErrAuthentication {
		t.Errorf("expected ErrAuthentication, got %v", err)
	}

	// 429 → ErrRateLimited
	err = classifyError("test", &apiError{StatusCode: 429, Body: "too many"})
	if err != processor.ErrRateLimited {
		t.Errorf("expected ErrRateLimited, got %v", err)
	}
}

func TestMapOrder_CaptureAmount(t *testing.T) {
	// PayPal's capture response has no amount on the purchase unit
	p := mapOrder(map[string]interface{}{
		"id": "O1", "status": "COMPLETED",
		"purchase_units": []interface{}{map[string]interface{}{
			"payments": map[string]interface{}{"captures": []interface{}{map[string]interface{}{
				"id": "C1", "amount": map[string]interface{}{"value": "19.99", "currency_code": "USD"},
			}}},
		}},
	})
	if p.Amount != 1999 || p.Currency != "USD" || GetCaptureID(p) != "C1" {
		t.Errorf("got %d %s, capture %s; want 1999 USD, capture C1", p.Amount, p.Currency, GetCaptureID(p))
	}
}
