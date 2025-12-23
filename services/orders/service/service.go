package service

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/dikach/gozon/pkg/models"
	"github.com/dikach/gozon/pkg/rabbitmq"
	"github.com/dikach/gozon/services/orders/repository"
)

type OrdersService struct {
	repo *repository.OrdersRepository
	rmq  *rabbitmq.RabbitMQ
}

func NewOrdersService(repo *repository.OrdersRepository, rmq *rabbitmq.RabbitMQ) *OrdersService {
	return &OrdersService{
		repo: repo,
		rmq:  rmq,
	}
}

func (s *OrdersService) CreateOrder(ctx context.Context, userID string, amount int64) (*models.Order, error) {
	// Generate order ID first to include in event
	orderID := models.GenerateEventID()

	// Create payment request event
	event := &models.PaymentRequestEvent{
		EventID:   models.GenerateEventID(),
		OrderID:   orderID,
		UserID:    userID,
		Amount:    amount,
		Timestamp: time.Now(),
	}
	eventData, _ := json.Marshal(event)

	// Create order AND save outbox message in ONE ATOMIC transaction
	order, err := s.repo.CreateOrderWithOutbox(ctx, orderID, userID, amount, string(eventData))
	if err != nil {
		return nil, err
	}

	return order, nil
}

func (s *OrdersService) GetOrder(ctx context.Context, orderID string) (*models.Order, error) {
	return s.repo.GetOrder(ctx, orderID)
}

func (s *OrdersService) GetUserOrders(ctx context.Context, userID string) ([]*models.Order, error) {
	return s.repo.GetOrdersByUserID(ctx, userID)
}

// StartOutboxProcessor sends pending messages from outbox to RabbitMQ
func (s *OrdersService) StartOutboxProcessor(ctx context.Context) {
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

func (s *OrdersService) processOutbox(ctx context.Context) {
	messages, err := s.repo.GetPendingOutboxMessages(ctx, 10)
	if err != nil {
		log.Printf("Failed to get outbox messages: %v", err)
		return
	}

	for _, msg := range messages {
		if err := s.rmq.Publish("payment_requests", []byte(msg.Payload)); err != nil {
			log.Printf("Failed to publish message %s: %v", msg.ID, err)
			continue
		}

		if err := s.repo.MarkOutboxMessageSent(ctx, msg.ID); err != nil {
			log.Printf("Failed to mark message %s as sent: %v", msg.ID, err)
		}
	}
}

// StartPaymentResultProcessor consumes payment results from RabbitMQ
func (s *OrdersService) StartPaymentResultProcessor(ctx context.Context) error {
	msgs, err := s.rmq.Consume("payment_results")
	if err != nil {
		return err
	}

	log.Println("Payment result processor started, waiting for messages...")

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-msgs:
			if !ok {
				return nil
			}

			var event models.PaymentResultEvent
			if err := json.Unmarshal(msg.Body, &event); err != nil {
				log.Printf("Failed to unmarshal payment result: %v", err)
				msg.Ack(false)
				continue
			}

			log.Printf("Processing payment result for order %s, success: %v", event.OrderID, event.Success)

			// Process with idempotency (inbox pattern)
			err := s.processPaymentResult(ctx, &event)
			if err != nil {
				log.Printf("Failed to process payment result: %v", err)
				msg.Nack(false, true)
				continue
			}

			msg.Ack(false)
		}
	}
}

func (s *OrdersService) processPaymentResult(ctx context.Context, event *models.PaymentResultEvent) error {
	// Check if already processed (inbox)
	processed, err := s.repo.IsMessageProcessed(ctx, event.EventID)
	if err != nil {
		return err
	}
	if processed {
		log.Printf("Message %s already processed, skipping", event.EventID)
		return nil
	}

	// Determine order status
	status := models.OrderStatusPaid
	if !event.Success {
		status = models.OrderStatusFailed
	}

	// Update order status AND save inbox message in ONE ATOMIC transaction
	return s.repo.ProcessPaymentResultAtomically(ctx, event.OrderID, status, event.EventID)
}
