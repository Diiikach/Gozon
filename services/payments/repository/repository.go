package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/dikach/gozon/pkg/models"
	"github.com/google/uuid"
)

type PaymentsRepository struct {
	db *sql.DB
}

func NewPaymentsRepository(db *sql.DB) *PaymentsRepository {
	return &PaymentsRepository{db: db}
}

func (r *PaymentsRepository) InitSchema(ctx context.Context) error {
	schema := `
		CREATE TABLE IF NOT EXISTS accounts (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id VARCHAR(255) UNIQUE NOT NULL,
			balance BIGINT NOT NULL DEFAULT 0,
			version INT NOT NULL DEFAULT 1,
			created_at TIMESTAMP DEFAULT NOW(),
			updated_at TIMESTAMP DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS transactions (
			id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			order_id VARCHAR(255) UNIQUE NOT NULL,
			user_id VARCHAR(255) NOT NULL,
			amount BIGINT NOT NULL,
			status VARCHAR(50) NOT NULL,
			created_at TIMESTAMP DEFAULT NOW()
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

		CREATE INDEX IF NOT EXISTS idx_outbox_status ON outbox(status);
		CREATE INDEX IF NOT EXISTS idx_inbox_event_id ON inbox(event_id);
		CREATE INDEX IF NOT EXISTS idx_transactions_order_id ON transactions(order_id);
	`
	_, err := r.db.ExecContext(ctx, schema)
	return err
}

func (r *PaymentsRepository) CreateAccount(ctx context.Context, userID string) (*models.Account, error) {
	account := &models.Account{
		ID:        uuid.New().String(),
		UserID:    userID,
		Balance:   0,
		Version:   1,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	_, err := r.db.ExecContext(ctx,
		`INSERT INTO accounts (id, user_id, balance, version, created_at, updated_at) 
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (user_id) DO NOTHING`,
		account.ID, account.UserID, account.Balance, account.Version, account.CreatedAt, account.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return r.GetAccountByUserID(ctx, userID)
}

func (r *PaymentsRepository) GetAccountByUserID(ctx context.Context, userID string) (*models.Account, error) {
	account := &models.Account{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, balance, version, created_at, updated_at FROM accounts WHERE user_id = $1`,
		userID,
	).Scan(&account.ID, &account.UserID, &account.Balance, &account.Version, &account.CreatedAt, &account.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, errors.New("account not found")
	}
	return account, err
}

func (r *PaymentsRepository) GetBalance(ctx context.Context, userID string) (int64, error) {
	var balance int64
	err := r.db.QueryRowContext(ctx,
		`SELECT balance FROM accounts WHERE user_id = $1`,
		userID,
	).Scan(&balance)

	if err == sql.ErrNoRows {
		return 0, errors.New("account not found")
	}
	return balance, err
}

func (r *PaymentsRepository) Deposit(ctx context.Context, userID string, amount int64) (*models.Account, error) {
	// CAS update for balance
	for i := 0; i < 3; i++ {
		account, err := r.GetAccountByUserID(ctx, userID)
		if err != nil {
			return nil, err
		}

		result, err := r.db.ExecContext(ctx,
			`UPDATE accounts SET balance = balance + $1, version = version + 1, updated_at = NOW()
			 WHERE user_id = $2 AND version = $3`,
			amount, userID, account.Version,
		)
		if err != nil {
			return nil, err
		}

		rowsAffected, _ := result.RowsAffected()
		if rowsAffected == 1 {
			return r.GetAccountByUserID(ctx, userID)
		}
	}
	return nil, errors.New("failed to update balance after retries")
}

// PaymentResult contains the result of payment processing
type PaymentResult struct {
	Success bool
	Reason  string
}

// ProcessPaymentAtomically processes payment, saves transaction, outbox and inbox in ONE transaction
// Uses FOR UPDATE for row-level locking (no need for CAS with version when using FOR UPDATE)
func (r *PaymentsRepository) ProcessPaymentAtomically(ctx context.Context, userID, orderID string, amount int64, eventID, resultEventID string) (*PaymentResult, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	// Get current account with row lock (FOR UPDATE locks until transaction ends)
	var balance int64
	err = tx.QueryRowContext(ctx,
		`SELECT balance FROM accounts WHERE user_id = $1 FOR UPDATE`,
		userID,
	).Scan(&balance)

	if err == sql.ErrNoRows {
		return nil, errors.New("account not found")
	}
	if err != nil {
		return nil, err
	}

	result := &PaymentResult{Success: true}

	if balance < amount {
		result.Success = false
		result.Reason = "insufficient balance"
		// Save failed transaction
		_, err = tx.ExecContext(ctx,
			`INSERT INTO transactions (id, order_id, user_id, amount, status, created_at)
			 VALUES ($1, $2, $3, $4, 'failed', NOW())`,
			uuid.New().String(), orderID, userID, amount,
		)
		if err != nil {
			return nil, err
		}
	} else {
		// Update balance (FOR UPDATE already locks, no CAS needed)
		_, err = tx.ExecContext(ctx,
			`UPDATE accounts SET balance = balance - $1, updated_at = NOW()
			 WHERE user_id = $2`,
			amount, userID,
		)
		if err != nil {
			return nil, err
		}

		// Save successful transaction
		_, err = tx.ExecContext(ctx,
			`INSERT INTO transactions (id, order_id, user_id, amount, status, created_at)
			 VALUES ($1, $2, $3, $4, 'success', NOW())`,
			uuid.New().String(), orderID, userID, amount,
		)
		if err != nil {
			return nil, err
		}
	}

	// Create outbox payload with correct success status
	outboxPayload := fmt.Sprintf(
		`{"event_id":"%s","order_id":"%s","success":%t,"reason":"%s","timestamp":"%s"}`,
		resultEventID, orderID, result.Success, result.Reason, time.Now().Format(time.RFC3339),
	)

	// Save outbox message (payment result) in the SAME transaction
	_, err = tx.ExecContext(ctx,
		`INSERT INTO outbox (event_type, payload, status, created_at) VALUES ($1, $2, 'pending', NOW())`,
		"payment_result", outboxPayload,
	)
	if err != nil {
		return nil, err
	}

	// Save inbox message in the SAME transaction
	_, err = tx.ExecContext(ctx,
		`INSERT INTO inbox (event_id, event_type, processed_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (event_id) DO NOTHING`,
		eventID, "payment_request",
	)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return result, nil
}

func (r *PaymentsRepository) GetTransactionByOrderID(ctx context.Context, orderID string) (*models.Transaction, error) {
	tx := &models.Transaction{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, order_id, user_id, amount, status, created_at FROM transactions WHERE order_id = $1`,
		orderID,
	).Scan(&tx.ID, &tx.OrderID, &tx.UserID, &tx.Amount, &tx.Status, &tx.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	return tx, err
}

// Inbox methods
func (r *PaymentsRepository) IsMessageProcessed(ctx context.Context, eventID string) (bool, error) {
	var count int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM inbox WHERE event_id = $1`,
		eventID,
	).Scan(&count)
	return count > 0, err
}

func (r *PaymentsRepository) SaveInboxMessage(ctx context.Context, eventID, eventType string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO inbox (event_id, event_type, processed_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (event_id) DO NOTHING`,
		eventID, eventType,
	)
	return err
}

// Outbox methods
func (r *PaymentsRepository) SaveOutboxMessage(ctx context.Context, eventType, payload string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO outbox (event_type, payload, status, created_at) VALUES ($1, $2, 'pending', NOW())`,
		eventType, payload,
	)
	return err
}

func (r *PaymentsRepository) GetPendingOutboxMessages(ctx context.Context, limit int) ([]*models.OutboxMessage, error) {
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

func (r *PaymentsRepository) MarkOutboxMessageSent(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE outbox SET status = 'sent', sent_at = NOW() WHERE id = $1`,
		id,
	)
	return err
}
