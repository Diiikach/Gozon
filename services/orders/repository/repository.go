package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/dikach/gozon/pkg/models"
)

type OrdersRepository struct {
	db *sql.DB
}

func NewOrdersRepository(db *sql.DB) *OrdersRepository {
	return &OrdersRepository{db: db}
}

func (r *OrdersRepository) InitSchema(ctx context.Context) error {
	schema := `
		CREATE TABLE IF NOT EXISTS orders (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id VARCHAR(255) NOT NULL,
			amount BIGINT NOT NULL,
			status VARCHAR(50) NOT NULL DEFAULT 'pending',
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS outbox (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			event_type VARCHAR(255) NOT NULL,
			payload TEXT NOT NULL,
			status VARCHAR(50) NOT NULL DEFAULT 'pending',
			created_at TIMESTAMP DEFAULT NOW(),
			sent_at TIMESTAMP
		);

		CREATE TABLE IF NOT EXISTS inbox (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			event_id VARCHAR(255) UNIQUE NOT NULL,
			event_type VARCHAR(255) NOT NULL,
			processed_at TIMESTAMP DEFAULT NOW()
		);

		CREATE INDEX IF NOT EXISTS idx_orders_user_id ON orders(user_id);
		CREATE INDEX IF NOT EXISTS idx_orders_status ON orders(status);
		CREATE INDEX IF NOT EXISTS idx_outbox_status ON outbox(status);
		CREATE INDEX IF NOT EXISTS idx_inbox_event_id ON inbox(event_id);
	`
	_, err := r.db.ExecContext(ctx, schema)
	return err
}

// CreateOrderWithOutbox creates order and saves outbox message in ONE transaction (Transactional Outbox)
func (r *OrdersRepository) CreateOrderWithOutbox(ctx context.Context, orderID string, userID string, amount int64, outboxPayload string) (*models.Order, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	order := &models.Order{
		ID:        orderID,
		UserID:    userID,
		Amount:    amount,
		Status:    models.OrderStatusPending,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	// Insert order
	_, err = tx.ExecContext(ctx,
		`INSERT INTO orders (id, user_id, amount, status, created_at, updated_at) 
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		order.ID, order.UserID, order.Amount, order.Status, order.CreatedAt, order.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	// Insert outbox message in the SAME transaction
	_, err = tx.ExecContext(ctx,
		`INSERT INTO outbox (event_type, payload, status, created_at) VALUES ($1, $2, 'pending', NOW())`,
		"payment_request", outboxPayload,
	)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return order, nil
}

func (r *OrdersRepository) GetOrder(ctx context.Context, orderID string) (*models.Order, error) {
	order := &models.Order{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, amount, status, created_at, updated_at FROM orders WHERE id = $1`,
		orderID,
	).Scan(&order.ID, &order.UserID, &order.Amount, &order.Status, &order.CreatedAt, &order.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	return order, err
}

func (r *OrdersRepository) GetOrdersByUserID(ctx context.Context, userID string) ([]*models.Order, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, user_id, amount, status, created_at, updated_at FROM orders WHERE user_id = $1 ORDER BY created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var orders []*models.Order
	for rows.Next() {
		order := &models.Order{}
		if err := rows.Scan(&order.ID, &order.UserID, &order.Amount, &order.Status, &order.CreatedAt, &order.UpdatedAt); err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, nil
}

func (r *OrdersRepository) UpdateOrderStatus(ctx context.Context, orderID, status string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE orders SET status = $1, updated_at = NOW() WHERE id = $2`,
		status, orderID,
	)
	return err
}

// ProcessPaymentResultAtomically updates order status and saves inbox message in ONE transaction
func (r *OrdersRepository) ProcessPaymentResultAtomically(ctx context.Context, orderID, status, eventID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Update order status
	_, err = tx.ExecContext(ctx,
		`UPDATE orders SET status = $1, updated_at = NOW() WHERE id = $2`,
		status, orderID,
	)
	if err != nil {
		return err
	}

	// Save inbox message in the SAME transaction
	_, err = tx.ExecContext(ctx,
		`INSERT INTO inbox (event_id, event_type, processed_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (event_id) DO NOTHING`,
		eventID, "payment_result",
	)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// Inbox methods
func (r *OrdersRepository) IsMessageProcessed(ctx context.Context, eventID string) (bool, error) {
	var count int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM inbox WHERE event_id = $1`,
		eventID,
	).Scan(&count)
	return count > 0, err
}

func (r *OrdersRepository) SaveInboxMessage(ctx context.Context, eventID, eventType string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO inbox (event_id, event_type, processed_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (event_id) DO NOTHING`,
		eventID, eventType,
	)
	return err
}

// Outbox methods
func (r *OrdersRepository) SaveOutboxMessage(ctx context.Context, eventType, payload string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO outbox (event_type, payload, status, created_at) VALUES ($1, $2, 'pending', NOW())`,
		eventType, payload,
	)
	return err
}

func (r *OrdersRepository) GetPendingOutboxMessages(ctx context.Context, limit int) ([]*models.OutboxMessage, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, event_type, payload, status, created_at FROM outbox WHERE status = 'pending' ORDER BY created_at LIMIT $1`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var messages []*models.OutboxMessage
	for rows.Next() {
		msg := &models.OutboxMessage{}
		if err := rows.Scan(&msg.ID, &msg.EventType, &msg.Payload, &msg.Status, &msg.CreatedAt); err != nil {
			return nil, err
		}
		messages = append(messages, msg)
	}
	return messages, nil
}

func (r *OrdersRepository) MarkOutboxMessageSent(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE outbox SET status = 'sent', sent_at = NOW() WHERE id = $1`,
		id,
	)
	return err
}
