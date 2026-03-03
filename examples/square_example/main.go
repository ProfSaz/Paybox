// Square payment example — demonstrates the PayBox unified interface with Square.
//
// Setup:
//  1. Sign up at https://developer.squareup.com
//  2. Create an application in the Developer Dashboard
//  3. Go to Credentials tab - copy Sandbox Access Token
//  4. Go to Locations tab - copy Sandbox Location ID
//  5. Add to your .env:
//     SQUARE_ACCESS_TOKEN=your_sandbox_token
//     SQUARE_LOCATION_ID=your_location_id
//  6. Run: go run examples/square_example/main.go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/profsaz/paybox/pkg/processor"
	"github.com/profsaz/paybox/pkg/square"
)

func main() {
	// Load credentials
	token := os.Getenv("SQUARE_ACCESS_TOKEN")
	locationID := os.Getenv("SQUARE_LOCATION_ID")
	if token == "" || locationID == "" {
		log.Fatal("Set SQUARE_ACCESS_TOKEN and SQUARE_LOCATION_ID in your .env")
	}

	// Create a Square processor (sandbox mode)
	proc := square.New(token, locationID, square.Config{UseSandbox: true})

	ctx := context.Background()
	fmt.Println("=== PayBox Square Example ===")
	fmt.Printf("Provider: %s\n\n", proc.ProviderName())

	// ── 1. Create a payment ─────────────────────────────
	fmt.Println("1. Creating a $15.00 payment...")
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        1500, // $15.00 in cents
		Currency:      "USD",
		Description:   "PayBox test payment via Square",
		PaymentMethod: "cnon:card-nonce-ok", // Sandbox test nonce
	})
	if err != nil {
		log.Fatalf("CreatePayment failed: %v", err)
	}
	fmt.Printf("   ✅ Payment: %s\n", payment.ID)
	fmt.Printf("   Status: %s | Amount: $%.2f %s\n\n",
		payment.Status, float64(payment.Amount)/100, payment.Currency)

	// ── 2. Retrieve the payment ─────────────────────────
	fmt.Println("2. Fetching payment details...")
	retrieved, err := proc.GetPayment(ctx, payment.ID)
	if err != nil {
		log.Fatalf("GetPayment failed: %v", err)
	}
	fmt.Printf("   ✅ Retrieved: %s (status: %s)\n\n", retrieved.ID, retrieved.Status)

	// ── 3. Partial refund ───────────────────────────────
	fmt.Println("3. Refunding $5.00 of the $15.00...")
	time.Sleep(1 * time.Second) // Give Square a moment to process
	refund, err := proc.RefundPayment(ctx, processor.RefundRequest{
		PaymentID: payment.ID,
		Amount:    500, // $5.00
		Reason:    "Customer requested partial refund",
	})
	if err != nil {
		log.Fatalf("RefundPayment failed: %v", err)
	}
	fmt.Printf("   ✅ Refund: %s (amount: $%.2f, status: %s)\n\n",
		refund.ID, float64(refund.Amount)/100, refund.Status)

	// ── 4. Test declined payment ────────────────────────
	fmt.Println("4. Testing declined card...")
	_, err = proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:        1000,
		Currency:      "USD",
		PaymentMethod: "cnon:card-nonce-declined",
	})
	if err != nil {
		fmt.Printf("   ✅ Correctly declined: %v\n\n", err)
	} else {
		fmt.Println("   ❌ Expected decline error but got success")
	}

	fmt.Println("=== Done! ===")
}
