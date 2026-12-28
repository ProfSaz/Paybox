package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	paystripe "github.com/ProfSaz/Paybox/pkg/stripe"
)

func main() {
	webhookSecret := os.Getenv("STRIPE_WEBHOOK_SECRET")
	if webhookSecret == "" {
		log.Fatal("❌ STRIPE_WEBHOOK_SECRET is not set.\n\n" +
			"To get it:\n" +
			"  1. Install Stripe CLI: https://stripe.com/docs/stripe-cli\n" +
			"  2. Run: stripe listen --forward-to localhost:4242/webhook\n" +
			"  3. Copy the whsec_... secret it prints\n" +
			"  4. Export it: export STRIPE_WEBHOOK_SECRET=whsec_...\n")
	}

	proc := paystripe.New(
		os.Getenv("STRIPE_SECRET_KEY"),
		paystripe.Config{WebhookSecret: webhookSecret},
	)

	http.HandleFunc("/webhook", func(w http.ResponseWriter, r *http.Request) {
		// Read the raw body
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "Failed to read body", http.StatusBadRequest)
			return
		}

		// Verify and parse the webhook. Pass the request headers through —
		// each provider reads the signature header(s) it needs.
		event, err := proc.VerifyWebhook(body, r.Header)
		if err != nil {
			log.Printf("❌ Webhook verification failed: %v", err)
			http.Error(w, "Invalid signature", http.StatusBadRequest)
			return
		}

		// Handle different event types
		switch event.Type {
		case "payment_intent.succeeded":
			log.Printf("✅ Payment succeeded! Event: %s", event.ID)
		case "payment_intent.payment_failed":
			log.Printf("❌ Payment failed! Event: %s", event.ID)
		case "charge.refunded":
			log.Printf("💰 Refund processed! Event: %s", event.ID)
		default:
			log.Printf("📨 Received event: %s (type: %s)", event.ID, event.Type)
		}

		// Always return 200 so Stripe knows you received it
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"received": true}`)
	})

	log.Println("🚀 Webhook server running on http://localhost:4242/webhook")
	log.Fatal(http.ListenAndServe(":4242", nil))
}
