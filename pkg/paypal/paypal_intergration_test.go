package paypal_test

import (
	"context"
	"os"
	"testing"

	"github.com/profsaz/paybox/pkg/paypal"
	"github.com/profsaz/paybox/pkg/processor"
)

func getTestClient(t *testing.T) *paypal.Client {
	t.Helper()
	clientID := os.Getenv("PAYPAL_CLIENT_ID")
	clientSecret := os.Getenv("PAYPAL_CLIENT_SECRET")
	if clientID == "" || clientSecret == "" {
		t.Skip("PAYPAL_CLIENT_ID or PAYPAL_CLIENT_SECRET not set — skipping integration test")
	}
	c, err := paypal.New(paypal.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		UseSandbox:   true,
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}
	return c
}

func TestIntegration_CreateOrder(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create a $15.00 order
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:      1500,
		Currency:    "USD",
		Description: "PayBox integration test",
		ReturnURL:   "https://example.com/return",
		Metadata: map[string]string{
			"cancel_url": "https://example.com/cancel",
		},
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	if payment.ID == "" {
		t.Fatal("expected order ID to be set")
	}
	if payment.Provider != "paypal" {
		t.Errorf("expected provider 'paypal', got '%s'", payment.Provider)
	}
	if payment.Amount != 1500 {
		t.Errorf("expected amount 1500, got %d", payment.Amount)
	}
	// PayPal orders always start as requires_action (needs buyer approval)
	if payment.Status != processor.StatusRequiresAction {
		t.Errorf("expected status 'requires_action', got '%s'", payment.Status)
	}
	if payment.RedirectURL == "" {
		t.Error("expected redirect URL to be set (for buyer approval)")
	}

	t.Logf("✅ Created order: %s", payment.ID)
	t.Logf("   Status: %s", payment.Status)
	t.Logf("   Amount: $%.2f %s", float64(payment.Amount)/100, payment.Currency)
	t.Logf("   Redirect URL: %s", payment.RedirectURL)
}

func TestIntegration_FetchOrder(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	// Create an order first
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:   2000,
		Currency: "USD",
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

	t.Logf("✅ Fetched order: %s (status: %s)", retrieved.ID, retrieved.Status)
}

func TestIntegration_CreateOrderMultipleCurrencies(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	currencies := []struct {
		currency string
		amount   int64
	}{
		{"USD", 1500},
		{"EUR", 2000},
		{"GBP", 1000},
	}

	for _, tc := range currencies {
		t.Run(tc.currency, func(t *testing.T) {
			payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
				Amount:   tc.amount,
				Currency: tc.currency,
			})
			if err != nil {
				t.Fatalf("CreatePayment failed for %s: %v", tc.currency, err)
			}

			if payment.Currency != tc.currency {
				t.Errorf("expected currency %s, got %s", tc.currency, payment.Currency)
			}

			t.Logf("✅ Created %s order: %s (amount: %d)", tc.currency, payment.ID, payment.Amount)
		})
	}
}

func TestIntegration_FetchNonexistent(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	_, err := proc.GetPayment(ctx, "FAKE_ORDER_ID_12345")
	if err == nil {
		t.Error("expected error for nonexistent order")
	}

	t.Logf("✅ Nonexistent order correctly returned error: %v", err)
}

// NOTE: To test capture and refund, you need to:
// 1. Create an order (TestIntegration_CreateOrder gives you the ID and redirect URL)
// 2. Open the redirect URL in a browser
// 3. Log in with your sandbox personal account (from PayPal Developer Dashboard → Sandbox Accounts)
// 4. Approve the payment
// 5. Then you can run the capture test with that order ID
//
// Example manual test:
//
//	ORDER_ID=<from step 1> go test ./pkg/paypal/ -v -run TestManual_CaptureAndRefund
//
// This test is skipped unless ORDER_ID is provided.
func TestManual_CaptureAndRefund(t *testing.T) {
	proc := getTestClient(t)
	ctx := context.Background()

	orderID := os.Getenv("ORDER_ID")
	if orderID == "" {
		t.Skip("ORDER_ID not set — this test requires a manually approved PayPal order")
	}

	// Step 1: Capture the approved order
	t.Log("Capturing order:", orderID)
	captured, err := proc.CaptureOrder(ctx, orderID)
	if err != nil {
		t.Fatalf("CaptureOrder failed: %v", err)
	}

	if captured.Status != processor.StatusSucceeded {
		t.Errorf("expected status 'succeeded' after capture, got '%s'", captured.Status)
	}

	captureID := paypal.GetCaptureID(captured)
	if captureID == "" {
		t.Fatal("expected capture_id in metadata")
	}

	t.Logf("✅ Captured order: %s → capture_id: %s", orderID, captureID)

	// Step 2: Refund the captured payment
	t.Log("Refunding capture:", captureID)
	refund, err := proc.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: captureID,
		Amount:    0, // Full refund
		Reason:    "PayBox integration test refund",
	})
	if err != nil {
		t.Fatalf("RefundPayment failed: %v", err)
	}

	if refund.ID == "" {
		t.Fatal("expected refund ID")
	}

	t.Logf("✅ Refund: %s (status: %s, amount: %d %s)",
		refund.ID, refund.Status, refund.Amount, refund.Currency)
}
