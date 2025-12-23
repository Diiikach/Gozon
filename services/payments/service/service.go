package service

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/dikach/gozon/pkg/models"
	"github.com/dikach/gozon/pkg/rabbitmq"
	"github.com/dikach/gozon/services/payments/repository"
)

type PaymentsService struct {
	repo *repository.PaymentsRepository
	rmq  *rabbitmq.RabbitMQ
}

func NewPaymentsService(repo *repository.PaymentsRepository, rmq *rabbitmq.RabbitMQ) *PaymentsService {
	return &PaymentsService{
		repo: repo,
		rmq:  rmq,
	}
}

func (s *PaymentsService) CreateAccount(ctx context.Context, userID string) (*models.Account, error) {
	return s.repo.CreateAccount(ctx, userID)
}

func (s *PaymentsService) GetBalance(ctx context.Context, userID string) (int64, error) {
	return s.repo.GetBalance(ctx, userID)
}

func (s *PaymentsService) Deposit(ctx context.Context, userID string, amount int64) (*models.Account, error) {
	return s.repo.Deposit(ctx, userID, amount)
}

// StartPaymentProcessor consumes payment requests from RabbitMQ
func (s *PaymentsService) StartPaymentProcessor(ctx context.Context) error {
	msgs, err := s.rmq.Consume("payment_requests")
	if err != nil {
		return err
	}

	log.Println("Payment processor started, waiting for messages...")

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-msgs:
			if !ok {
				return nil
			}

			var event models.PaymentRequestEvent
			if err := json.Unmarshal(msg.Body, &event); err != nil {
				log.Printf("Failed to unmarshal payment request: %v", err)
				msg.Ack(false)
				continue
			}

			log.Printf("Processing payment request for order %s, amount %d", event.OrderID, event.Amount)

			// Process payment with idempotency (inbox pattern)
			err := s.processPayment(ctx, &event)
			if err != nil {
				log.Printf("Failed to process payment: %v", err)
				msg.Nack(false, true)
				continue
			}

			msg.Ack(false)
		}
	}
}

func (s *PaymentsService) processPayment(ctx context.Context, event *models.PaymentRequestEvent) error {
	// Check if already processed (inbox) - idempotency check
	processed, err := s.repo.IsMessageProcessed(ctx, event.EventID)
	if err != nil {
		return err
	}
	if processed {
		log.Printf("Message %s already processed, skipping", event.EventID)
		return nil
	}

	// Check if order already has a transaction (idempotency by order_id)
	existing, err := s.repo.GetTransactionByOrderID(ctx, event.OrderID)
	if err != nil {
		return err
	}
	if existing != nil {
		log.Printf("Order %s already has transaction, skipping", event.OrderID)
		// Still need to save inbox to prevent reprocessing
		return s.repo.SaveInboxMessage(ctx, event.EventID, "payment_request")
	}

	// Generate result event ID
	resultEventID := models.GenerateEventID()

	// Process payment ATOMICALLY: balance update + transaction + outbox + inbox
	// All in ONE database transaction
	result, err := s.repo.ProcessPaymentAtomically(
		ctx,
		event.UserID,
		event.OrderID,
		event.Amount,
		event.EventID,
		resultEventID,
	)

	if err != nil {
		// Real error - need to retry
		return err
	}

	if !result.Success {
		log.Printf("Payment failed for order %s: %s", event.OrderID, result.Reason)
	} else {
		log.Printf("Payment successful for order %s", event.OrderID)
	}

	return nil
}

// StartOutboxProcessor sends pending messages from outbox to RabbitMQ
func (s *PaymentsService) StartOutboxProcessor(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.processOutbox(ctx)
		}
	}
}

func (s *PaymentsService) processOutbox(ctx context.Context) {
	messages, err := s.repo.GetPendingOutboxMessages(ctx, 10)
	if err != nil {
		log.Printf("Failed to get outbox messages: %v", err)
		return
	}

	for _, msg := range messages {
		if err := s.rmq.Publish("payment_results", []byte(msg.Payload)); err != nil {
			log.Printf("Failed to publish message %s: %v", msg.ID, err)
			continue
		}

		if err := s.repo.MarkOutboxMessageSent(ctx, msg.ID); err != nil {
			log.Printf("Failed to mark message %s as sent: %v", msg.ID, err)
		}
	}
}
