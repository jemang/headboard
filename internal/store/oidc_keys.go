package store

import (
	"context"
	"fmt"
	"time"
)

// OIDCKey is a key that signs ID tokens. Sealed is the private key as the
// provider encrypted it; the store never opens it.
type OIDCKey struct {
	KID       string
	Sealed    string
	CreatedAt time.Time
}

// OIDCKeys lists the signing keys, newest first: the first one signs, the
// rest are still published for tokens issued before a rotation.
func (s *Store) OIDCKeys(ctx context.Context) ([]OIDCKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kid, sealed, created_at FROM oidc_keys ORDER BY created_at DESC, kid`)
	if err != nil {
		return nil, fmt.Errorf("listing signing keys: %w", err)
	}
	defer rows.Close()

	var out []OIDCKey

	for rows.Next() {
		var k OIDCKey
		if err := rows.Scan(&k.KID, &k.Sealed, intoTime(&k.CreatedAt)); err != nil {
			return nil, fmt.Errorf("scanning signing key: %w", err)
		}

		out = append(out, k)
	}

	return out, rows.Err()
}

// AddOIDCKey stores a new signing key.
func (s *Store) AddOIDCKey(ctx context.Context, k OIDCKey) error {
	if k.CreatedAt.IsZero() {
		k.CreatedAt = time.Now()
	}

	_, err := s.db.ExecContext(ctx, `INSERT INTO oidc_keys (kid, sealed, created_at) VALUES (?, ?, ?)`,
		k.KID, k.Sealed, k.CreatedAt.UTC().Format(timeFormat))
	if err != nil {
		return fmt.Errorf("storing signing key: %w", err)
	}

	return nil
}

// PruneOIDCKeys removes all but the newest keep keys and reports how many went.
func (s *Store) PruneOIDCKeys(ctx context.Context, keep int) (int, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM oidc_keys WHERE kid NOT IN (
		SELECT kid FROM oidc_keys ORDER BY created_at DESC, kid LIMIT ?)`, keep)
	if err != nil {
		return 0, fmt.Errorf("pruning signing keys: %w", err)
	}

	n, _ := res.RowsAffected()

	return int(n), nil
}
