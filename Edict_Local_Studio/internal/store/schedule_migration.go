package store

import "context"

// Keep the legacy status constraint intact. phase refines active states only.
func (s *Store) migrateSchedule(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations WHERE name='schedule_history_v1'").Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		_, err = tx.ExecContext(ctx, `
 -- Optional department and private notes for reusable people.
 ALTER TABLE team_members ADD COLUMN department TEXT NOT NULL DEFAULT '';
 ALTER TABLE team_members ADD COLUMN notes TEXT NOT NULL DEFAULT '';
 -- Empty phase uses status. testing and review refine in_progress.
 ALTER TABLE project_schedule ADD COLUMN phase TEXT NOT NULL DEFAULT '' CHECK(phase IN ('','testing','review'));
 -- Earliest known due date, local YYYY-MM-DD, and count of subsequent extensions.
 ALTER TABLE project_schedule ADD COLUMN original_due TEXT NOT NULL DEFAULT '';
 ALTER TABLE project_schedule ADD COLUMN extensions INTEGER NOT NULL DEFAULT 0;
 -- UTC timestamps for last progress/status change and acceptance. Empty means pending.
 ALTER TABLE project_schedule ADD COLUMN progress_at TEXT NOT NULL DEFAULT '';
 ALTER TABLE project_schedule ADD COLUMN completed_at TEXT NOT NULL DEFAULT '';
 UPDATE project_schedule SET original_due=due_date,
 progress_at=COALESCE((SELECT created_at FROM schedule_events WHERE schedule_id=project_schedule.id ORDER BY id DESC LIMIT 1),updated_at);
 -- Human-readable field changes and optional extension justification. Old events have neither.
 ALTER TABLE schedule_events ADD COLUMN changes TEXT NOT NULL DEFAULT '';
 ALTER TABLE schedule_events ADD COLUMN reason TEXT NOT NULL DEFAULT '';
 -- Local delivery attempts without credentials, message body or recipient identifiers.
 CREATE TABLE schedule_deliveries (
 id INTEGER PRIMARY KEY, -- chronological attempt number
 delivery_key TEXT NOT NULL, -- daily digest date or schedule ID and stage
 title TEXT NOT NULL, -- display label
 failure TEXT NOT NULL, -- sanitized reason, empty on success
 attempted_at TEXT NOT NULL -- UTC RFC3339
 );
 -- Look up previously successful digests by day.
 CREATE INDEX delivery_by_key ON schedule_deliveries(delivery_key,failure);
 INSERT INTO schema_migrations(name) VALUES('schedule_history_v1');`)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
