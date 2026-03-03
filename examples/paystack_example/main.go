// Example: Using PayBox with Paystack
//
// Paystack is an African payment processor (acquired by Stripe) that supports
// cards, bank transfers, USSD, and mobile money in Nigeria, Ghana, South Africa, and Kenya.
//
// Flow:
//  1. Initialize transaction → get authorization_url
//  2. Redirect customer to authorization_url (Paystack's hosted checkout)
//  3. Customer pays using card / bank transfer / USSD
//  4. Verify transaction to confirm payment
//
// Test cards:
//   - Card: 4084 0840 8408 4081 | Expiry: any future date | CVV: 408 | OTP: 123456
//
// Run: make run-paystack
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/profsaz/paybox/pkg/paystack"
	"github.com/profsaz/paybox/pkg/processor"
)

func main() {
	secretKey := os.Getenv("PAYSTACK_SECRET_KEY")
	if secretKey == "" {
		log.Fatal("PAYSTACK_SECRET_KEY not set. Get yours at https://dashboard.paystack.com/#/settings/developers")
	}

	// Create a Paystack processor — implements the same interface as Stripe, Square, PayPal
	var proc processor.PaymentProcessor = paystack.New(secretKey)

	fmt.Printf("Provider: %s\n\n", proc.ProviderName())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// --- Step 1: Initialize a payment ---
	fmt.Println("=== Creating ₦5,000 Payment ===")
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        500000, // ₦5,000.00 in kobo
		Currency:      "NGN",
		Description:   "PayBox Demo — Paystack",
		CustomerEmail: "customer@example.com",
		ReturnURL:     "https://example.com/payment/callback",
		Metadata: map[string]string{
			"order_id": "ORD-PAYSTACK-001",
		},
	})
	if err != nil {
		log.Fatalf("CreatePayment failed: %v", err)
	}

	fmt.Printf("  Reference:    %s\n", payment.ID)
	fmt.Printf("  Status:       %s\n", payment.Status)
	fmt.Printf("  Amount:       %d kobo (₦%.2f)\n", payment.Amount, float64(payment.Amount)/100)
	fmt.Printf("  Currency:     %s\n", payment.Currency)

	if payment.RedirectURL != "" {
		fmt.Printf("\n  → Checkout URL: %s\n", payment.RedirectURL)
		fmt.Println("  → Open this URL in your browser to complete payment")
		fmt.Println("  → Test card: 4084 0840 8408 4081 | Exp: 12/30 | CVV: 408 | OTP: 123456")
	}

	// --- Step 2: Verify the transaction ---
	fmt.Println("\n=== Verifying Transaction ===")
	verified, err := proc.GetPayment(ctx, payment.ID)
	if err != nil {
		log.Fatalf("GetPayment (verify) failed: %v", err)
	}

	fmt.Printf("  Status:  %s\n", verified.Status)
	fmt.Printf("  Amount:  %d kobo\n", verified.Amount)

	if verified.Status == processor.StatusRequiresAction || verified.Status == processor.StatusCanceled {
		fmt.Println("\n  ℹ  Payment not yet completed.")
		fmt.Println("  → Open the checkout URL above, pay with the test card,")
		fmt.Println("    then verify again with:")
		fmt.Printf("    PAYSTACK_TX_REF=%s make paystack-manual\n", payment.ID)
	}

	// --- Summary ---
	fmt.Println("\n=== Paystack vs Other Providers ===")
	fmt.Println("  Stripe:   CreatePayment → succeeded (instant, server-side)")
	fmt.Println("  Square:   CreatePayment → succeeded (instant, server-side)")
	fmt.Println("  PayPal:   CreatePayment → requires_action (redirect to PayPal)")
	fmt.Println("  Paystack: CreatePayment → requires_action (redirect to Paystack checkout)")
	fmt.Println()
	fmt.Println("  Same interface, same CreatePayment() call — but Paystack and PayPal")
	fmt.Println("  return a redirect URL for the customer to complete payment.")
	fmt.Println("  Your app just checks payment.Status and payment.RedirectURL.")
}
