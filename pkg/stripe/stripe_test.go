package stripe

import (
	"context"
	"net/http"
	"testing"

	"github.com/ProfSaz/Paybox/pkg/processor"
	gostripe "github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/webhook"
)

func TestProviderName(t *testing.T) {
	c := New("sk_test_fake")
	if c.ProviderName() != "stripe" {
		t.Errorf("expected provider name 'stripe', got '%s'", c.ProviderName())
	}
}

func TestCreatePaymentValidation(t *testing.T) {
	c := New("sk_test_fake")
	ctx := context.Background()

	tests := []struct {
		name    string
		req     processor.CreatePaymentRequest
		wantErr error
	}{
		{
			name:    "zero amount",
			req:     processor.CreatePaymentRequest{Amount: 0, Currency: "usd"},
			wantErr: processor.ErrInvalidAmount,
		},
		{
			name:    "negative amount",
			req:     processor.CreatePaymentRequest{Amount: -100, Currency: "usd"},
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
	c := New("sk_test_fake")
	ctx := context.Background()

	_, err := c.GetPayment(ctx, "")
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound for empty ID, got %v", err)
	}
}

func TestRefundPaymentValidation(t *testing.T) {
	c := New("sk_test_fake")
	ctx := context.Background()

	_, err := c.RefundPayment(ctx, processor.RefundRequest{PaymentID: ""})
	if err != processor.ErrPaymentNotFound {
		t.Errorf("expected ErrPaymentNotFound for empty PaymentID, got %v", err)
	}
}

func TestVerifyWebhookNoSecret(t *testing.T) {
	c := New("sk_test_fake")

	_, err := c.VerifyWebhook([]byte("{}"), http.Header{})
	if err == nil {
		t.Error("expected error when webhook secret is not configured")
	}
}

func TestMapStatus(t *testing.T) {
	tests := []struct {
		stripe   gostripe.PaymentIntentStatus
		expected processor.PaymentStatus
	}{
		{gostripe.PaymentIntentStatusSucceeded, processor.StatusSucceeded},
		{gostripe.PaymentIntentStatusCanceled, processor.StatusCanceled},
		{gostripe.PaymentIntentStatusProcessing, processor.StatusPending},
		{gostripe.PaymentIntentStatusRequiresAction, processor.StatusRequiresAction},
		{gostripe.PaymentIntentStatusRequiresConfirmation, processor.StatusRequiresAction},
		{gostripe.PaymentIntentStatusRequiresPaymentMethod, processor.StatusRequiresAction},
		{"something_unknown", processor.StatusPending},
	}

	for _, tt := range tests {
		t.Run(string(tt.stripe), func(t *testing.T) {
			got := mapStatus(tt.stripe)
			if got != tt.expected {
				t.Errorf("mapStatus(%q) = %q, want %q", tt.stripe, got, tt.expected)
			}
		})
	}
}

func TestConfigWithWebhookSecret(t *testing.T) {
	c := New("sk_test_fake", Config{WebhookSecret: "whsec_test123"})
	if c.webhookSecret != "whsec_test123" {
		t.Errorf("expected webhook secret to be set")
	}
}

func TestVerifyWebhook(t *testing.T) {
	c := New("sk_test_fake", Config{WebhookSecret: "whsec_test"})

	// The account's API version can be older than the SDK's
	for _, version := range []string{gostripe.APIVersion, "2024-06-20"} {
		payload := []byte(`{"id":"evt_1","object":"event","api_version":"` + version +
			`","type":"payment_intent.succeeded","data":{"object":{"id":"pi_1"}}}`)
		signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: "whsec_test"})
		headers := http.Header{}
		headers.Set("Stripe-Signature", signed.Header)

		event, err := c.VerifyWebhook(payload, headers)
		if err != nil || event.ID != "evt_1" || event.Type != "payment_intent.succeeded" {
			t.Errorf("version %s: event %+v, error %v", version, event, err)
		}
		if _, err := c.VerifyWebhook(append(payload, ' '), headers); err != processor.ErrWebhookInvalid {
			t.Errorf("version %s: changed payload gave %v, want ErrWebhookInvalid", version, err)
		}
	}
}
