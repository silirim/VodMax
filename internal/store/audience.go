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
// primary one, which is the file on disk when there is one (catalog.Select).
func (a Audience) card() string {
	return "i.visible = 1 AND i.primary_variant = 1 AND " + a.allows("i")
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
