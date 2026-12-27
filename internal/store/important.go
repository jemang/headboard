package store

import (
	"context"
	"fmt"
	"time"
)

// ImportantDevices returns the ids of the devices marked important.
func (s *Store) ImportantDevices(ctx context.Context) (map[uint64]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT node_id FROM important_devices`)
	if err != nil {
		return nil, fmt.Errorf("listing important devices: %w", err)
	}
	defer rows.Close()

	out := map[uint64]bool{}

	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning important device: %w", err)
		}

		out[id] = true
	}

	return out, rows.Err()
}

// SetDeviceImportant marks a device important or clears the mark. Setting
// what is already set changes nothing.
func (s *Store) SetDeviceImportant(ctx context.Context, nodeID uint64, important bool, now time.Time) error {
	var err error
	if important {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO important_devices (node_id, created_at) VALUES (?, ?) ON CONFLICT (node_id) DO NOTHING`,
			nodeID, now.UTC().Format(time.RFC3339))
	} else {
		_, err = s.db.ExecContext(ctx, `DELETE FROM important_devices WHERE node_id = ?`, nodeID)
	}
	if err != nil {
		return fmt.Errorf("marking device %d important=%v: %w", nodeID, important, err)
	}

	return nil
}
