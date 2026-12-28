# PayBox

A unified Go library providing a consistent interface for integrating multiple payment processors. Switch between Stripe, Square, PayPal, and Paystack with minimal code changes.

## 🎯 What This Project Does

PayBox abstracts away the differences between payment processors, allowing you to:

- **Write once, use anywhere**: Implement payment logic once and swap processors easily
- **Compare providers**: Test different processors without rewriting your code
- **Learn payment integration**: Understand how different payment systems work through a consistent API
- **Build payment-agnostic applications**: Let your users choose their preferred payment provider

## ✨ Supported Payment Processors

| Provider | SDK | Auth | Payment Flow | Status |
|----------|-----|------|-------------|--------|
| **Stripe** | Official Go SDK | API key | Server-side completion | ✅ Complete |
| **Square** | Official Go SDK | Access token | Server-side completion | ✅ Complete |
| **PayPal** | Raw HTTP (no SDK) | OAuth2 client credentials | Browser redirect | ✅ Complete |
| **Paystack** | Raw HTTP (no SDK) | Bearer token | Browser redirect | ✅ Complete |

### Supported Operations
- ✅ Create payments/charges
- ✅ Retrieve payment details
- ✅ Process refunds (full and partial)
- ✅ Webhook verification

## 🚀 Quick Start

### Installation
```bash
go get github.com/ProfSaz/Paybox
```

### Basic Usage
```go
package main

import (
    "context"
    "fmt"
    "log"

    "github.com/ProfSaz/Paybox/pkg/processor"
    "github.com/ProfSaz/Paybox/pkg/stripe"
)

func main() {
    proc := stripe.New("sk_test_your_stripe_key")

    payment, err := proc.CreatePayment(context.Background(), processor.CreatePaymentRequest{
        Amount:        2000, // $20.00 in cents
        Currency:      "usd",
        Description:   "Order #1234",
        CustomerEmail: "customer@example.com",
    })
    if err != nil {
        log.Fatal(err)
    }

    fmt.Printf("Payment created: %s (Status: %s)\n", payment.ID, payment.Status)
}
```

### Switching Providers

The whole point of PayBox — swap providers with two lines:
```go
// Stripe — server-side completion
stripeProc := stripe.New(os.Getenv("STRIPE_SECRET_KEY"))

// Square — server-side completion, different auth
squareProc := square.New(os.Getenv("SQUARE_ACCESS_TOKEN"), os.Getenv("SQUARE_LOCATION_ID"),
    square.Config{UseSandbox: true}) // leave out for production

// PayPal — OAuth2, redirect-based flow
paypalProc, err := paypal.New(paypal.Config{
    ClientID:     os.Getenv("PAYPAL_CLIENT_ID"),
    ClientSecret: os.Getenv("PAYPAL_CLIENT_SECRET"),
    UseSandbox:   true, // leave out for production
})

// Paystack — Bearer token, redirect-based flow
paystackProc := paystack.New(os.Getenv("PAYSTACK_SECRET_KEY"))

// Your payment logic stays the same
func processPayment(proc processor.PaymentProcessor) {
    payment, err := proc.CreatePayment(ctx, request)
    if err != nil {
        log.Fatal(err)
    }

    switch payment.Status {
    case processor.StatusSucceeded:
        // Stripe/Square: payment done
    case processor.StatusRequiresAction:
        // PayPal/Paystack: redirect customer to payment.RedirectURL
    }
}
```

## 🏗️ Project Structure
```
paybox/
├── pkg/
│   ├── processor/       # Core interface and shared types
│   ├── stripe/          # Stripe implementation (official SDK)
│   ├── square/          # Square implementation (official SDK)
│   ├── paypal/          # PayPal implementation (raw HTTP)
│   └── paystack/        # Paystack implementation (raw HTTP)
├── examples/
│   ├── stripe_example/
│   ├── square_example/
│   ├── paypal_example/
│   ├── paystack_example/
│   ├── comparison_example/
│   └── webhook_server/
├── Makefile
└── .env.example
```

## 🔑 Getting Sandbox Credentials

All processors provide free test environments — no real money, no KYC for test mode:

| Processor | Signup Link | Time to Setup |
|-----------|-------------|---------------|
| Stripe | [dashboard.stripe.com](https://dashboard.stripe.com/register) | ~2 minutes |
| Square | [developer.squareup.com](https://developer.squareup.com/) | ~2 minutes |
| PayPal | [developer.paypal.com](https://developer.paypal.com/) | ~5 minutes |
| Paystack | [dashboard.paystack.com](https://dashboard.paystack.com/) | ~2 minutes |

Copy the environment template and add your keys:
```bash
cp .env.example .env
```

## 🧪 Testing

```bash
# Unit tests — no API keys needed
make unit
make stripe-unit
make square-unit
make paypal-unit
make paystack-unit

# Integration tests — requires .env with sandbox keys
make integration
make stripe-integration
make square-integration
make paypal-integration
make paystack-integration

# Run examples
make run-stripe
make run-square
make run-paypal
make run-paystack
```

## 📖 Core Interface

```go
type PaymentProcessor interface {
    CreatePayment(ctx context.Context, req CreatePaymentRequest) (*Payment, error)
    GetPayment(ctx context.Context, paymentID string) (*Payment, error)
    RefundPayment(ctx context.Context, req RefundRequest) (*Refund, error)
    VerifyWebhook(payload []byte, headers http.Header) (*WebhookEvent, error)
    ProviderName() string
}
```

The same `CreatePayment()` call handles:
- **Immediate completion** (Stripe, Square) → `status: succeeded`
- **Redirect-based approval** (PayPal, Paystack) → `status: requires_action` + `RedirectURL`
- **Different auth mechanisms** (API key, OAuth2, Bearer token)
- **Different amount formats** (cents vs decimal strings)
- **SDK vs raw HTTP** implementations

See [pkg/processor/processor.go](pkg/processor/processor.go) for the complete interface and types.

## 🎓 What You'll Learn

By exploring this project, you'll understand:
- How payment processors work under the hood
- Common patterns in payment API design (SDK vs raw HTTP)
- Handling redirect-based vs server-side payment flows
- OAuth2 token management for APIs without SDKs
- Webhook verification across different providers
- Building provider-agnostic abstractions in Go

## 🤝 Contributing

### Adding a New Payment Processor
1. Fork the repository
2. Create a new package under `pkg/` (e.g., `pkg/adyen/`)
3. Implement the `processor.PaymentProcessor` interface
4. Add unit tests and integration tests
5. Add an example in `examples/`
6. Submit a pull request

## ⚠️ Important Notes

- **Sandbox/testing only**: All examples use test credentials
- **Never commit real API keys**: Use `.env` files and keep them out of git
- **Test card numbers**: Each provider has their own test cards — see their docs

## 📄 License

MIT License — see [LICENSE](LICENSE) file for details.