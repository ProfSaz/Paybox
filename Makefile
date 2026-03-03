# PayBox — Multi-Provider Payment Integration
# Makefile for running tests and examples across all providers.

.PHONY: help test unit integration
.PHONY: stripe-unit stripe-integration run-stripe
.PHONY: square-unit square-integration run-square
.PHONY: paypal-unit paypal-integration run-paypal
.PHONY: paystack-unit paystack-integration paystack-manual run-paystack
.PHONY: tree fmt run-comparison

help:
	@echo "PayBox — Multi-Provider Payment Integration"
	@echo ""
	@echo "Unit tests (no API keys needed):"
	@echo "  make stripe-unit       Run Stripe unit tests"
	@echo "  make square-unit       Run Square unit tests"
	@echo "  make paypal-unit       Run PayPal unit tests"
	@echo "  make paystack-unit     Run Paystack unit tests"
	@echo "  make unit              Run ALL unit tests"
	@echo ""
	@echo "Integration tests (requires .env with API keys):"
	@echo "  make stripe-integration    Run Stripe sandbox tests"
	@echo "  make square-integration    Run Square sandbox tests"
	@echo "  make paypal-integration    Run PayPal sandbox tests"
	@echo "  make paystack-integration  Run Paystack test mode tests"
	@echo "  make integration           Run ALL integration tests"
	@echo ""
	@echo "Examples:"
	@echo "  make run-stripe        Run Stripe example"
	@echo "  make run-square        Run Square example"
	@echo "  make run-paypal        Run PayPal example"
	@echo "  make run-paystack      Run Paystack example"
	@echo ""
	@echo "Manual tests (after browser-completed payments):"
	@echo "  make paystack-manual   Verify & refund a completed Paystack payment"
	@echo "                         Requires: PAYSTACK_TX_REF=<reference>"

# --- All ---
unit:
	go test ./pkg/... -v -run 'Test[^IM]'

integration:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go test ./pkg/... -v -run 'TestIntegration' -count=1

# --- Stripe ---
stripe-unit:
	go test ./pkg/stripe/ -v -run 'Test[^I]'

stripe-integration:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go test ./pkg/stripe/ -v -run 'TestIntegration' -count=1

run-stripe:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go run examples/stripe_example/main.go

# --- Square ---
square-unit:
	go test ./pkg/square/ -v -run 'Test[^I]'

square-integration:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go test ./pkg/square/ -v -run 'TestIntegration' -count=1

run-square:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go run examples/square_example/main.go

# --- PayPal ---
paypal-unit:
	go test ./pkg/paypal/ -v -run 'Test[^IM]'

paypal-integration:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go test ./pkg/paypal/ -v -run 'TestIntegration' -count=1

run-paypal:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go run examples/paypal_example/main.go

# --- Paystack ---
paystack-unit:
	go test ./pkg/paystack/ -v -run 'Test[^IM]'

paystack-integration:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go test ./pkg/paystack/ -v -run 'TestIntegration' -count=1

paystack-manual:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go test ./pkg/paystack/ -v -run 'TestManual' -count=1

run-paystack:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go run examples/paystack_example/main.go

tree: 
	@echo "Project Structure:"
	@tree -L 6 | pbcopy # Copy tree output to clipboard for easy sharing
	@echo "Directory tree copied to clipboard!"

run-comparison:
	@test -f .env && export $$(grep -v '^#' .env | xargs) ; \
	go run examples/comparison_example/main.go

fmt:
	go fmt ./...