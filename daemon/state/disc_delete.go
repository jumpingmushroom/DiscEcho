package state

import (
	"context"
	"database/sql"
	"errors"
)

// The deletes below fold the "no jobs reference this disc" check into the
// DELETE itself. jobs.disc_id is ON DELETE CASCADE, so a separate
// check-then-delete lets a job created in between be silently wiped.

// DeleteDiscIfNoJobs deletes the disc only when no job references it.
// Reports whether a row was deleted; false means the disc is missing or
// has job history (the caller distinguishes via GetDisc if it matters).
func (s *Store) DeleteDiscIfNoJobs(ctx context.Context, id string) (bool, error) {
	res, err := s.db.Conn().ExecContext(ctx, `
		DELETE FROM discs
		WHERE id = ?
		  AND NOT EXISTS (SELECT 1 FROM jobs WHERE jobs.disc_id = ?)`, id, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeleteOrphanDiscOnDrive atomically deletes the most-recent disc bound to
// driveID that has no job history and returns its id. Used by the eject
// paths so Drive.CurrentDiscID stops resolving to a phantom disc after
// the user ejects without ripping. Returns "" + nil when nothing matched.
func (s *Store) DeleteOrphanDiscOnDrive(ctx context.Context, driveID string) (string, error) {
	if driveID == "" {
		return "", nil
	}
	var id string
	err := s.db.Conn().QueryRowContext(ctx, `
		DELETE FROM discs
		WHERE id = (
			SELECT id FROM discs
			WHERE drive_id = ?
			  AND NOT EXISTS (SELECT 1 FROM jobs WHERE jobs.disc_id = discs.id)
			ORDER BY created_at DESC
			LIMIT 1)
		RETURNING id`, driveID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return id, nil
}
