package store

import (
	"context"
	"time"
)

// ScheduleDelivery is a local, credential-free delivery result.
type ScheduleDelivery struct {
	Title       string `json:"title"`
	Failure     string `json:"failure"`
	AttemptedAt string `json:"attemptedAt"`
}

// ScheduleDeliveries lists the latest 50 delivery attempts.
func (s *Store) ScheduleDeliveries(ctx context.Context) ([]ScheduleDelivery, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT title,failure,attempted_at FROM schedule_deliveries ORDER BY id DESC LIMIT 50")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []ScheduleDelivery{}
	for rows.Next() {
		var d ScheduleDelivery
		if err = rows.Scan(&d.Title, &d.Failure, &d.AttemptedAt); err != nil {
			return nil, err
		}
		entries = append(entries, d)
	}
	return entries, rows.Err()
}

// DigestSent checks for a successful summary on this local date.
func (s *Store) DigestSent(ctx context.Context, key string) (bool, error) {
	var sent bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schedule_deliveries WHERE delivery_key=? AND failure='')", key).Scan(&sent)
	return sent, err
}

// LogDelivery saves the attempt and its optional schedule deduplication mark atomically.
func (s *Store) LogDelivery(ctx context.Context, id, key, title, failure string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	deliveryKey := key
	if id != "" {
		deliveryKey = id + ":" + key
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO schedule_deliveries(delivery_key,title,failure,attempted_at) VALUES(?,?,?,?)", deliveryKey, title, failure, now); err != nil {
		return err
	}
	if id != "" && failure == "" {
		if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO schedule_reminders(schedule_id,reminder_key,sent_at) VALUES(?,?,?)", id, key, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
