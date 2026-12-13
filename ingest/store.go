package ingest

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	DB *pgxpool.Pool
}

type Receipt struct {
	EventID string `json:"event_id"`
	Bucket  string `json:"bucket"`
	State   string `json:"state"`
}

func (store Store) Record(ctx context.Context, event Event) (Receipt, error) {
	var receipt Receipt
	err := store.DB.QueryRow(ctx, `
		INSERT INTO usage_event (account, event_id, meter, quantity, occurred_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (account, event_id) DO NOTHING
		RETURNING event_id::text, to_char(bucket AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`,
		event.Account, event.EventID, event.Meter, event.Quantity, event.OccurredAt,
	).Scan(&receipt.EventID, &receipt.Bucket)
	if errors.Is(err, pgx.ErrNoRows) {
		var existing Event
		err = store.DB.QueryRow(ctx, `
			SELECT event_id::text, meter, quantity, occurred_at,
			       to_char(bucket AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
			FROM usage_event WHERE account = $1 AND event_id = $2`,
			event.Account, event.EventID,
		).Scan(&receipt.EventID, &existing.Meter, &existing.Quantity, &existing.OccurredAt, &receipt.Bucket)
		if err != nil {
			return Receipt{}, err
		}
		if event.Meter != existing.Meter || event.Quantity != existing.Quantity || !event.OccurredAt.Equal(existing.OccurredAt) {
			return Receipt{}, ErrConflict
		}
		receipt.State = "duplicate"
		return receipt, nil
	}
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) && pgError.Code == "23503" {
		return Receipt{}, ErrUnknown
	}
	receipt.State = "accepted"
	return receipt, err
}

func (store Store) Replay(ctx context.Context, account, period string) (int64, error) {
	if !slugPattern.MatchString(account) {
		return 0, ErrInvalid
	}
	start, end, err := Window(period)
	if err != nil {
		return 0, err
	}
	var found bool
	if err = store.DB.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM account WHERE slug = $1)", account).Scan(&found); err != nil {
		return 0, err
	}
	if !found {
		return 0, ErrUnknown
	}
	rows, err := store.DB.Exec(ctx, `
		INSERT INTO dirty_hour (account, bucket)
		SELECT DISTINCT account, bucket FROM usage_event
		WHERE account = $1 AND bucket >= $2 AND bucket < $3
		ORDER BY account, bucket
		ON CONFLICT (account, bucket) DO UPDATE SET queued_at = LEAST(dirty_hour.queued_at, EXCLUDED.queued_at)`,
		account, start, end)
	return rows.RowsAffected(), err
}
