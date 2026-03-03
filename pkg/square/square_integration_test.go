package square_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/profsaz/paybox/pkg/processor"
	"github.com/profsaz/paybox/pkg/square"
)

func getTestClient(t *testing.T) *square.Client {
	t.Helper()
	token := os.Getenv("SQUARE_ACCESS_TOKEN")
	locationID := os.Getenv("SQUARE_LOCATION_ID")
	if token == "" || locationID == "" {
		t.Skip("SQUARE_ACCESS_TOKEN or SQUARE_LOCATION_ID not set — skipping integration test")
	}
	return square.New(token, locationID, square.Config{UseSandbox: true})
}

func TestIntegration_CreatePayment(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create a $15.00 payment using sandbox test nonce
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        1500,
		Currency:      "USD",
		Description:   "Integration test payment",
		PaymentMethod: "cnon:card-nonce-ok", // Square's sandbox success token
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	if payment.ID == "" {
		t.Fatal("expected payment ID to be set")
	}
	if payment.Provider != "square" {
		t.Errorf("expected provider 'square', got '%s'", payment.Provider)
	}
	if payment.Amount != 1500 {
		t.Errorf("expected amount 1500, got %d", payment.Amount)
	}
	if payment.Status != processor.StatusSucceeded {
		t.Errorf("expected status 'succeeded', got '%s'", payment.Status)
	}

	t.Logf("✅ Created payment: %s (status: %s, amount: %d %s)",
		payment.ID, payment.Status, payment.Amount, payment.Currency)
}

func TestIntegration_GetPayment(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create a payment first
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        2000,
		Currency:      "USD",
		Description:   "Fetch test payment",
		PaymentMethod: "cnon:card-nonce-ok",
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	// Fetch it back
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

	t.Logf("✅ Fetched payment: %s (status: %s)", retrieved.ID, retrieved.Status)
}

func TestIntegration_PartialRefund(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create a $30.00 payment
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        3000,
		Currency:      "USD",
		Description:   "Partial refund test",
		PaymentMethod: "cnon:card-nonce-ok",
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	// Wait a moment for Square to process
	time.Sleep(1 * time.Second)

	// Refund $10.00 of the $30.00
	refund, err := proc.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: payment.ID,
		Amount:    1000,
		Reason:    "Partial refund test",
	})
	if err != nil {
		t.Fatalf("RefundPayment failed: %v", err)
	}

	if refund.ID == "" {
		t.Fatal("expected refund ID to be set")
	}
	if refund.Amount != 1000 {
		t.Errorf("expected refund amount 1000, got %d", refund.Amount)
	}

	t.Logf("✅ Partial refund: %s ($%d of $%d payment %s)",
		refund.ID, refund.Amount, payment.Amount, payment.ID)
}

func TestIntegration_FullRefund(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create a $20.00 payment
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        2000,
		Currency:      "USD",
		Description:   "Full refund test",
		PaymentMethod: "cnon:card-nonce-ok",
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	time.Sleep(1 * time.Second)

	// Full refund (amount = 0 means full)
	refund, err := proc.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: payment.ID,
		Amount:    0,
		Reason:    "Full refund test",
	})
	if err != nil {
		t.Fatalf("RefundPayment failed: %v", err)
	}

	if refund.Amount != 2000 {
		t.Errorf("expected full refund amount 2000, got %d", refund.Amount)
	}

	t.Logf("✅ Full refund: %s (amount: %d, payment: %s)", refund.ID, refund.Amount, payment.ID)
}

func TestIntegration_DeclinedPayment(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Use the declined card nonce
	_, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        1000,
		Currency:      "USD",
		Description:   "Declined payment test",
		PaymentMethod: "cnon:card-nonce-declined",
	})
	if err == nil {
		t.Fatal("expected error for declined card, got nil")
	}

	t.Logf("✅ Declined card correctly returned error: %v", err)
}

func TestIntegration_NoPaymentMethod(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// No payment method → should return requires_action
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:   5000,
		Currency: "USD",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if payment.Status != processor.StatusRequiresAction {
		t.Errorf("expected requires_action, got %s", payment.Status)
	}

	t.Logf("✅ No payment method correctly returned: %s", payment.Status)
}
