package store

import (
	"context"
	"database/sql"
	"errors"
)

// Audience is what a profile may be shown; the zero value sees everything.
type Audience struct {
	NoAdult   bool // kids profiles
	LocalOnly bool // only films and series on the server's disk: never a provider's connection
}

func onDisk(alias string) string {
	return alias + `.subscription_id IN (SELECT id FROM subscription WHERE kind = 'local')`
}

// allows is the condition on one version of a title.
func (a Audience) allows(alias string) string {
	cond := "1"
	if a.NoAdult {
		cond += " AND " + alias + ".adult = 0"
	}
	if a.LocalOnly {
		cond += " AND " + onDisk(alias)
	}
	return cond
}

// card is the condition that leaves one version (alias i) per title: the
// primary one. That may be a provider's, so an audience of the files on disk
// gets the first of those instead.
func (a Audience) card() string {
	if !a.LocalOnly {
		return "i.visible = 1 AND i.primary_variant = 1 AND " + a.allows("i")
	}
	return "i.visible = 1 AND " + a.allows("i") + ` AND NOT EXISTS (SELECT 1 FROM item d WHERE i.group_key <> ''
		AND d.kind = i.kind AND d.group_key = i.group_key AND d.id < i.id AND d.available = 1 AND d.visible = 1 AND ` + a.allows("d") + `)`
}

// ItemOnDisk reports whether an item is a file of a local collection
// (downloads included).
func (s *Store) ItemOnDisk(ctx context.Context, id int64) (bool, error) {
	var local bool
	err := s.r.QueryRowContext(ctx, `SELECT `+onDisk("i")+` FROM item i WHERE i.id = ?`, id).Scan(&local)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return local, err
}
