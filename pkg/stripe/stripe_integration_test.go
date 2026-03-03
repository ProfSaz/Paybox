package stripe_test

import (
	"context"
	"os"
	"testing"

	"github.com/profsaz/paybox/pkg/processor"
	"github.com/profsaz/paybox/pkg/stripe"
)

// getTestClient returns a Stripe client using your sandbox key.
// Tests are skipped automatically if STRIPE_SECRET_KEY is not set.
func getTestClient(t *testing.T) *stripe.Client {
	t.Helper()
	key := os.Getenv("STRIPE_SECRET_KEY")
	if key == "" {
		t.Skip("STRIPE_SECRET_KEY not set — skipping integration test")
	}
	return stripe.New(key)
}

func TestIntegration_CreateAndGetPayment(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create a payment using Stripe's test card
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        1500, // $15.00
		Currency:      "usd",
		Description:   "Integration test payment",
		CustomerEmail: "test@example.com",
		PaymentMethod: "pm_card_visa", // Stripe's built-in test payment method
		Metadata: map[string]string{
			"test": "true",
		},
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	// Verify the payment was created correctly
	if payment.ID == "" {
		t.Fatal("expected payment ID to be set")
	}
	if payment.Provider != "stripe" {
		t.Errorf("expected provider 'stripe', got '%s'", payment.Provider)
	}
	if payment.Amount != 1500 {
		t.Errorf("expected amount 1500, got %d", payment.Amount)
	}
	if payment.Currency != "usd" {
		t.Errorf("expected currency 'usd', got '%s'", payment.Currency)
	}
	if payment.Status != processor.StatusSucceeded {
		t.Errorf("expected status 'succeeded', got '%s'", payment.Status)
	}

	t.Logf("✅ Created payment: %s (status: %s) ($%.2f)", payment.ID, payment.Status, float64(payment.Amount)/100)

	// Now retrieve it
	retrieved, err := proc.GetPayment(ctx, payment.ID)
	if err != nil {
		t.Fatalf("GetPayment failed: %v", err)
	}

	if retrieved.ID != payment.ID {
		t.Errorf("expected ID %s, got %s", payment.ID, retrieved.ID)
	}
	if retrieved.Amount != payment.Amount {
		t.Errorf("expected amount %d, got %d", payment.Amount, retrieved.Amount)
	}

	t.Logf("✅ Retrieved payment: %s", retrieved.ID)
}

func TestIntegration_PartialRefund(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create a payment first
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        3000, // $30.00
		Currency:      "usd",
		Description:   "Refund test payment",
		PaymentMethod: "pm_card_visa",
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	// Partial refund of $10.00
	ref, err := proc.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: payment.ID,
		Amount:    1000,
		Reason:    "requested_by_customer",
	})
	if err != nil {
		t.Fatalf("RefundPayment failed: %v", err)
	}

	if ref.Amount != 1000 {
		t.Errorf("expected refund amount 1000, got %d", ref.Amount)
	}
	if ref.PaymentID != payment.ID {
		t.Errorf("expected payment ID %s, got %s", payment.ID, ref.PaymentID)
	}

	t.Logf("✅ Partial refund: %s ($%.2f)", ref.ID, float64(ref.Amount)/100)
}

func TestIntegration_FullRefund(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create and immediately full-refund
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        2000,
		Currency:      "usd",
		Description:   "Full refund test",
		PaymentMethod: "pm_card_visa",
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	ref, err := proc.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: payment.ID,
		Amount:    0, // 0 = full refund
	})
	if err != nil {
		t.Fatalf("Full refund failed: %v", err)
	}

	if ref.Amount != 2000 {
		t.Errorf("expected full refund of 2000, got %d", ref.Amount)
	}

	t.Logf("✅ Full refund: %s ($%.2f)", ref.ID, float64(ref.Amount)/100)
}

func TestIntegration_PaymentWithoutMethod(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create a payment WITHOUT a payment method.
	// This is the typical flow: create intent → return client_secret to frontend.
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:   5000,
		Currency: "usd",
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	// Payment should be in requires_action state (needs frontend to complete)
	if payment.Status != processor.StatusRequiresAction {
		t.Errorf("expected status 'requires_action', got '%s'", payment.Status)
	}
	if payment.ClientSecret == "" {
		t.Error("expected client_secret to be set for frontend confirmation")
	}

	t.Logf("✅ Created intent (needs frontend): %s (secret: %s...)", payment.ID, payment.ClientSecret[:20])
}

func TestIntegration_DeclinedCard(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Use Stripe's test card that always declines
	_, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        1000,
		Currency:      "usd",
		PaymentMethod: "pm_card_chargeDeclined",
	})

	// This should return an error
	if err == nil {
		t.Fatal("expected error for declined card, got nil")
	}

	t.Logf("✅ Declined card correctly returned error: %v", err)
}
