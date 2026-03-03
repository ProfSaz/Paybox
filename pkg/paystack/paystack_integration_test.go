package paystack

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/profsaz/paybox/pkg/processor"
)

// Integration tests require PAYSTACK_SECRET_KEY env var set.
// Get your test key from: https://dashboard.paystack.com/#/settings/developers
//
// Run: make paystack-integration

func getTestClient(t *testing.T) *Client {
	key := os.Getenv("PAYSTACK_SECRET_KEY")
	if key == "" {
		t.Skip("PAYSTACK_SECRET_KEY not set — skipping integration test")
	}
	return New(key)
}

// TestIntegration_InitializeTransaction creates a transaction and
// gets the authorization_url for the Paystack checkout.
func TestIntegration_InitializeTransaction(t *testing.T) {
	c := getTestClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	payment, err := c.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        500000, // ₦5,000.00 in kobo
		Currency:      "NGN",
		CustomerEmail: "test@example.com",
		Description:   "PayBox integration test",
		ReturnURL:     "https://example.com/callback",
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	t.Logf("Payment ID (reference): %s", payment.ID)
	t.Logf("Status: %s", payment.Status)
	t.Logf("Redirect URL: %s", payment.RedirectURL)

	// Paystack always returns requires_action — customer must pay on checkout
	if payment.Status != processor.StatusRequiresAction {
		t.Errorf("expected status requires_action, got %s", payment.Status)
	}

	if payment.RedirectURL == "" {
		t.Error("expected non-empty RedirectURL")
	}

	if !strings.Contains(payment.RedirectURL, "paystack") {
		t.Errorf("RedirectURL should point to Paystack checkout, got: %s", payment.RedirectURL)
	}

	if payment.ID == "" {
		t.Error("expected non-empty payment reference")
	}

	if payment.Amount != 500000 {
		t.Errorf("expected amount 500000, got %d", payment.Amount)
	}

	if payment.Currency != "NGN" {
		t.Errorf("expected currency NGN, got %s", payment.Currency)
	}

	if payment.Provider != "paystack" {
		t.Errorf("expected provider paystack, got %s", payment.Provider)
	}
}

// TestIntegration_InitializeAndVerify creates a transaction, then
// verifies it (should be "abandoned" since no one paid on checkout).
func TestIntegration_InitializeAndVerify(t *testing.T) {
	c := getTestClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Step 1: Initialize
	payment, err := c.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        100000, // ₦1,000.00
		Currency:      "NGN",
		CustomerEmail: "verify@example.com",
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	t.Logf("Created transaction: %s", payment.ID)

	// Step 2: Verify (will be "abandoned" since no one paid)
	verified, err := c.VerifyTransaction(ctx, payment.ID)
	if err != nil {
		t.Fatalf("VerifyTransaction failed: %v", err)
	}

	t.Logf("Verified status: %s", verified.Status)
	t.Logf("Amount: %d", verified.Amount)

	// Unpaid transaction should be abandoned → canceled
	if verified.Status != processor.StatusCanceled && verified.Status != processor.StatusPending {
		t.Logf("Note: status is '%s' — expected 'canceled' or 'pending' for unpaid transaction", verified.Status)
	}

	if verified.Amount != 100000 {
		t.Errorf("expected amount 100000, got %d", verified.Amount)
	}
}

// TestIntegration_MultipleCurrencies tests initializing transactions
// in different supported currencies.
func TestIntegration_MultipleCurrencies(t *testing.T) {
	c := getTestClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Paystack supports NGN, GHS, ZAR, USD, KES depending on your account
	currencies := []struct {
		currency string
		amount   int64
		label    string
	}{
		{"NGN", 500000, "₦5,000.00"},
	}

	for _, tc := range currencies {
		t.Run(tc.currency, func(t *testing.T) {
			payment, err := c.CreatePayment(ctx, processor.CreatePaymentRequest{
				Amount:        tc.amount,
				Currency:      tc.currency,
				CustomerEmail: "multi@example.com",
				Description:   fmt.Sprintf("Test %s payment", tc.currency),
			})
			if err != nil {
				t.Fatalf("CreatePayment (%s) failed: %v", tc.currency, err)
			}

			t.Logf("%s: %s (%s) → %s", tc.currency, tc.label, payment.ID, payment.RedirectURL)

			if payment.Status != processor.StatusRequiresAction {
				t.Errorf("expected requires_action, got %s", payment.Status)
			}
			if payment.RedirectURL == "" {
				t.Error("expected non-empty RedirectURL")
			}
		})
	}
}

// TestIntegration_FetchNonexistent tests fetching a transaction that doesn't exist.
func TestIntegration_FetchNonexistent(t *testing.T) {
	c := getTestClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, err := c.GetPayment(ctx, "nonexistent_ref_12345")
	if err == nil {
		t.Error("expected error for nonexistent transaction")
	}
	t.Logf("Got expected error: %v", err)
}

// TestIntegration_WithMetadata tests that custom metadata is passed through.
func TestIntegration_WithMetadata(t *testing.T) {
	c := getTestClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	payment, err := c.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        200000,
		Currency:      "NGN",
		CustomerEmail: "meta@example.com",
		Metadata: map[string]string{
			"order_id":    "ORD-12345",
			"customer_id": "CUST-789",
		},
	})
	if err != nil {
		t.Fatalf("CreatePayment failed: %v", err)
	}

	t.Logf("Payment with metadata: %s", payment.ID)
	if payment.Status != processor.StatusRequiresAction {
		t.Errorf("expected requires_action, got %s", payment.Status)
	}
}

// --- Manual Tests (require browser-completed payment) ---
// To test capture and refund:
// 1. Run: make run-paystack
// 2. Open the printed authorization_url in browser
// 3. Use test card: 4084 0840 8408 4081, expiry: any future, CVV: 408, OTP: 123456
// 4. Set PAYSTACK_TX_REF=<reference> and run:
//    PAYSTACK_TX_REF=xxx go test ./pkg/paystack/ -v -run TestManual -count=1

func TestManual_VerifyCompletedTransaction(t *testing.T) {
	c := getTestClient(t)
	ref := os.Getenv("PAYSTACK_TX_REF")
	if ref == "" {
		t.Skip("PAYSTACK_TX_REF not set — skipping manual test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	payment, err := c.VerifyTransaction(ctx, ref)
	if err != nil {
		t.Fatalf("VerifyTransaction failed: %v", err)
	}

	t.Logf("Status: %s", payment.Status)
	t.Logf("Amount: %d", payment.Amount)
	t.Logf("Currency: %s", payment.Currency)
	t.Logf("Channel: %s", payment.Metadata["channel"])
	t.Logf("Gateway: %s", payment.Metadata["gateway_response"])

	if payment.Status != processor.StatusSucceeded {
		t.Errorf("expected succeeded, got %s", payment.Status)
	}
}

func TestManual_RefundTransaction(t *testing.T) {
	c := getTestClient(t)
	ref := os.Getenv("PAYSTACK_TX_REF")
	if ref == "" {
		t.Skip("PAYSTACK_TX_REF not set — skipping manual refund test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Full refund (amount = 0)
	refund, err := c.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: ref,
		Reason:    "PayBox integration test refund",
	})
	if err != nil {
		t.Fatalf("RefundPayment failed: %v", err)
	}

	t.Logf("Refund ID: %s", refund.ID)
	t.Logf("Refund Status: %s", refund.Status)
	t.Logf("Refund Amount: %d", refund.Amount)
}
