// PayPal payment example — demonstrates the PayBox unified interface with PayPal.
//
// Setup:
//  1. Go to https://developer.paypal.com → Log in (or sign up free)
//  2. Go to Apps & Credentials → Create App (select "Sandbox")
//  3. Copy the Client ID and Secret
//  4. Add to your .env:
//     PAYPAL_CLIENT_ID=your_sandbox_client_id
//     PAYPAL_CLIENT_SECRET=your_sandbox_secret
//  5. Run: go run examples/paypal_example/main.go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/profsaz/paybox/pkg/paypal"
	"github.com/profsaz/paybox/pkg/processor"
)

func main() {
	clientID := os.Getenv("PAYPAL_CLIENT_ID")
	clientSecret := os.Getenv("PAYPAL_CLIENT_SECRET")
	if clientID == "" || clientSecret == "" {
		log.Fatal("Set PAYPAL_CLIENT_ID and PAYPAL_CLIENT_SECRET in your .env")
	}

	proc, err := paypal.New(paypal.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		UseSandbox:   true,
	})
	if err != nil {
		log.Fatalf("Failed to create PayPal client: %v", err)
	}

	ctx := context.Background()
	fmt.Println("=== PayBox PayPal Example ===")
	fmt.Printf("Provider: %s\n\n", proc.ProviderName())

	// 1. Create an order
	fmt.Println("1. Creating a $15.00 order...")
	payment, err := proc.CreatePayment(ctx, processor.CreatePaymentRequest{
		Amount:      1500,
		Currency:    "USD",
		Description: "PayBox test payment via PayPal",
		ReturnURL:   "https://example.com/success",
		Metadata: map[string]string{
			"cancel_url": "https://example.com/cancel",
			"custom_id":  "paybox_test_001",
		},
	})
	if err != nil {
		log.Fatalf("CreatePayment failed: %v", err)
	}
	fmt.Printf("   ✅ Order ID: %s\n", payment.ID)
	fmt.Printf("   Status: %s\n", payment.Status)
	fmt.Printf("   Amount: $%.2f %s\n\n", float64(payment.Amount)/100, payment.Currency)

	// 2. Show the approval URL
	fmt.Println("2. Buyer approval required!")
	fmt.Printf("   🔗 Redirect URL: %s\n\n", payment.RedirectURL)
	fmt.Println("   To complete in sandbox:")
	fmt.Println("   a. Open the redirect URL in your browser")
	fmt.Println("   b. Log in with sandbox PERSONAL account credentials")
	fmt.Println("   c. Click 'Pay Now' to approve")
	fmt.Println()

	// 3. Fetch order
	fmt.Println("3. Fetching order details...")
	retrieved, err := proc.GetPayment(ctx, payment.ID)
	if err != nil {
		log.Fatalf("GetPayment failed: %v", err)
	}
	fmt.Printf("   ✅ Retrieved: %s (status: %s)\n\n", retrieved.ID, retrieved.Status)

	// 4. Next steps
	fmt.Println("4. After buyer approves, capture with:")
	fmt.Printf("   captured, _ := proc.CaptureOrder(ctx, \"%s\")\n\n", payment.ID)
	fmt.Println("5. Then refund with:")
	fmt.Println("   captureID := paypal.GetCaptureID(captured)")
	fmt.Println("   proc.RefundPayment(ctx, processor.RefundRequest{PaymentID: captureID})")
	fmt.Println("\n=== Done! ===")
}
