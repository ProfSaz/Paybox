// This is used to run the same payment across all four providers
//
// This demonstrates the whole point of PayBox — one interface, four providers.
// The same CreatePayment() call handles:
//   - Stripe: immediate completion via official SDK
//   - Square: immediate completion via official SDK
//   - PayPal: redirect flow via raw HTTP + OAuth2
//   - Paystack: redirect flow via raw HTTP + Bearer token
//
// Run: make run-comparison
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ProfSaz/Paybox/pkg/paypal"
	"github.com/ProfSaz/Paybox/pkg/paystack"
	"github.com/ProfSaz/Paybox/pkg/processor"
	"github.com/ProfSaz/Paybox/pkg/square"
	"github.com/ProfSaz/Paybox/pkg/stripe"
)

func main() {
	fmt.Println("╔══════════════════════════════════════════════════╗")
	fmt.Println("║   PayBox — Multi-Provider Payment Comparison    ║")
	fmt.Println("╚══════════════════════════════════════════════════╝")
	fmt.Println()

	// Build list of available providers based on env vars
	providers := []processor.PaymentProcessor{}

	if key := os.Getenv("STRIPE_SECRET_KEY"); key != "" {
		providers = append(providers, stripe.New(key))
	}

	if token := os.Getenv("SQUARE_ACCESS_TOKEN"); token != "" {
		locID := os.Getenv("SQUARE_LOCATION_ID")
		if locID != "" {
			providers = append(providers, square.New(token, locID, square.Config{UseSandbox: true}))
		}
	}

	if clientID := os.Getenv("PAYPAL_CLIENT_ID"); clientID != "" {
		secret := os.Getenv("PAYPAL_CLIENT_SECRET")
		if secret != "" {
			paypalProc, err := paypal.New(paypal.Config{
				ClientID:     clientID,
				ClientSecret: secret,
				UseSandbox:   true,
			})
			if err == nil {
				providers = append(providers, paypalProc)
			}
		}
	}

	if key := os.Getenv("PAYSTACK_SECRET_KEY"); key != "" {
		providers = append(providers, paystack.New(key))
	}

	if len(providers) == 0 {
		fmt.Println("No providers configured. Add API keys to your .env file:")
		fmt.Println("  STRIPE_SECRET_KEY=sk_test_...")
		fmt.Println("  SQUARE_ACCESS_TOKEN=...")
		fmt.Println("  SQUARE_LOCATION_ID=...")
		fmt.Println("  PAYPAL_CLIENT_ID=...")
		fmt.Println("  PAYPAL_CLIENT_SECRET=...")
		fmt.Println("  PAYSTACK_SECRET_KEY=sk_test_...")
		os.Exit(1)
	}

	fmt.Printf("Found %d provider(s): ", len(providers))
	names := []string{}
	for _, p := range providers {
		names = append(names, p.ProviderName())
	}
	fmt.Println(strings.Join(names, ", "))
	fmt.Println()

	// Run the same payment through each provider
	for _, proc := range providers {
		runPayment(proc)
	}

	// Summary
	fmt.Println("╔══════════════════════════════════════════════════╗")
	fmt.Println("║                    Summary                      ║")
	fmt.Println("╚══════════════════════════════════════════════════╝")
	fmt.Println()
	fmt.Println("Same CreatePayment() call, different results:")
	fmt.Println("  Stripe:   status=succeeded    (payment complete)")
	fmt.Println("  Square:   status=succeeded    (payment complete)")
	fmt.Println("  PayPal:   status=requires_action (redirect to PayPal)")
	fmt.Println("  Paystack: status=requires_action (redirect to checkout)")
	fmt.Println()
	fmt.Println("Your app just checks payment.Status and payment.RedirectURL.")
	fmt.Println("The interface handles everything else.")
}

func runPayment(proc processor.PaymentProcessor) {
	name := proc.ProviderName()
	fmt.Printf("── %s %s\n", strings.ToUpper(name), strings.Repeat("─", 45-len(name)))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Same request for every provider
	req := processor.CreatePaymentRequest{
		Amount:        1500, // $15.00 / ₦15.00 — in smallest currency unit
		Currency:      currencyFor(name),
		Description:   "PayBox Comparison Test",
		CustomerEmail: "test@example.com",
		ReturnURL:     "https://example.com/callback",
	}

	// For Stripe/Square,  a payment method for immediate completion is needed in the request.
	if name == "stripe" {
		req.PaymentMethod = "pm_card_visa"
	} else if name == "square" {
		req.PaymentMethod = "cnon:card-nonce-ok"
	}

	payment, err := proc.CreatePayment(ctx, req)
	if err != nil {
		fmt.Printf("  ❌ Error: %v\n\n", err)
		return
	}

	fmt.Printf("  ID:       %s\n", payment.ID)
	fmt.Printf("  Status:   %s\n", payment.Status)
	fmt.Printf("  Amount:   %s %.2f\n", payment.Currency, float64(payment.Amount)/100)

	if payment.RedirectURL != "" {
		fmt.Printf("  Redirect: %s\n", payment.RedirectURL)
	}

	switch payment.Status {
	case processor.StatusSucceeded:
		fmt.Printf("  → ✅ Payment complete. Deliver the goods.\n")
	case processor.StatusRequiresAction:
		fmt.Printf("  → 🔗 Redirect customer to complete payment.\n")
	case processor.StatusPending:
		fmt.Printf("  → ⏳ Payment pending. Wait for webhook.\n")
	}

	fmt.Println()
}

// currencyFor returns the natural currency for each provider's test environment.
func currencyFor(provider string) string {
	switch provider {
	case "paystack":
		return "NGN"
	default:
		return "USD"
	}
}
