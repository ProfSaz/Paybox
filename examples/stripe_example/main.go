package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/profsaz/paybox/pkg/processor"
	paystripe "github.com/profsaz/paybox/pkg/stripe"
)

func main() {
	apiKey := os.Getenv("STRIPE_SECRET_KEY")
	if apiKey == "" {
		log.Fatal("❌ STRIPE_SECRET_KEY is not set.\n\n" +
			"To get your test key:\n" +
			"  1. Go to https://dashboard.stripe.com/register\n" +
			"  2. Navigate to Developers → API keys\n" +
			"  3. Copy your Secret key (starts with sk_test_)\n" +
			"  4. Run: export STRIPE_SECRET_KEY=sk_test_your_key_here\n")
	}

	proc := paystripe.New(apiKey)
	ctx := context.Background()

	fmt.Printf(" Using provider: %s\n\n", proc.ProviderName())

	// ─── Create a payment ────────────────────────────────
	fmt.Println("━━━ Creating Payment ($20.00) ━━━")

	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        2000,
		Currency:      "usd",
		Description:   "PayBox Stripe Example - Order #1234",
		CustomerEmail: "customer@example.com",
		PaymentMethod: "pm_card_visa",
		Metadata: map[string]string{
			"order_id": "1234",
			"source":   "paybox_example",
		},
	})
	if err != nil {
		log.Fatalf("❌ Failed to create payment: %v", err)
	}

	fmt.Printf("  ID:       %s\n", payment.ID)
	fmt.Printf("  Amount:   $%.2f %s\n", float64(payment.Amount)/100, payment.Currency)
	fmt.Printf("  Status:   %s\n", payment.Status)
	fmt.Printf("  Created:  %s\n\n", payment.CreatedAt.Format("2006-01-02 15:04:05"))

	// ─── Retrieve the payment ─────────────────────────────
	fmt.Println("━━━ Retrieving Payment ━━━")

	retrieved, err := proc.GetPayment(ctx, payment.ID)
	if err != nil {
		log.Fatalf("❌ Failed to get payment: %v", err)
	}

	fmt.Printf("  ID:     %s\n", retrieved.ID)
	fmt.Printf("  Status: %s ✓\n\n", retrieved.Status)

	// ─── Partial refund ──────────────────────────────────
	fmt.Println("━━━ Partial Refund ($5.00) ━━━")

	partialRefund, err := proc.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: payment.ID,
		Amount:    500,
		Reason:    "requested_by_customer",
	})
	if err != nil {
		log.Fatalf("❌ Failed to refund: %v", err)
	}

	fmt.Printf("  Refund ID: %s\n", partialRefund.ID)
	fmt.Printf("  Amount:    $%.2f %s\n", float64(partialRefund.Amount)/100, partialRefund.Currency)
	fmt.Printf("  Status:    %s\n\n", partialRefund.Status)

	// ─── Full refund ─────────────────────────────────────
	fmt.Println("━━━ Full Refund (remaining $15.00) ━━━")

	fullRefund, err := proc.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: payment.ID,
		Amount:    0,
	})
	if err != nil {
		log.Fatalf("❌ Failed to refund: %v", err)
	}

	fmt.Printf("  Refund ID: %s\n", fullRefund.ID)
	fmt.Printf("  Amount:    $%.2f %s\n", float64(fullRefund.Amount)/100, fullRefund.Currency)
	fmt.Printf("  Status:    %s\n\n", fullRefund.Status)

	// ─── Final state ─────────────────────────────────────
	fmt.Println("━━━ Final Payment State ━━━")

	final, err := proc.GetPayment(ctx, payment.ID)
	if err != nil {
		log.Fatalf("❌ Failed to get payment: %v", err)
	}

	fmt.Printf("  Status: %s\n\n", final.Status)
	fmt.Println("✅ All operations completed!")
	fmt.Printf("   View in dashboard: https://dashboard.stripe.com/test/payments/%s\n", payment.ID)
}
