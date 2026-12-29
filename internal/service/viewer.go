package service

import (
	"context"

	"github.com/silirim/vodmax/internal/store"
)

// Viewer is who is watching: the profile whose favourites and progress
// are used, and whether it is a kids profile (adult content is then never
// listed or opened, whatever the client asks).
type Viewer struct {
	ProfileID int64
	Kids      bool
	LocalOnly bool // only films and series on the server's disk
}

func (v Viewer) audience() store.Audience {
	return store.Audience{NoAdult: v.Kids, LocalOnly: v.LocalOnly}
}

type viewerKey struct{}

// WithViewer attaches the viewer of a request.
func WithViewer(ctx context.Context, v Viewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, v)
}

// viewerOf returns the request's viewer; internal work (recorder,
// scheduled jobs) acts as the default profile.
func viewerOf(ctx context.Context) Viewer {
	if v, ok := ctx.Value(viewerKey{}).(Viewer); ok {
		return v
	}
	return Viewer{ProfileID: DefaultProfile}
}

// allowItem hides adult items from kids profiles, and everything that is
// not on the server's disk from the profiles limited to it, as if they did
// not exist. Every way to a provider's stream passes here.
func (s *Service) allowItem(ctx context.Context, itemID int64) error {
	v := viewerOf(ctx)
	if v.LocalOnly {
		if local, err := s.st.ItemOnDisk(ctx, itemID); err != nil {
			return err
		} else if !local {
			return store.ErrNotFound
		}
	}
	if !v.Kids {
		return nil
	}
	adult, err := s.st.ItemAdult(ctx, itemID)
	if err != nil {
		return err
	}
	if adult {
		return store.ErrNotFound
	}
	return nil
}

func (s *Service) allowGroup(ctx context.Context, groupKey string) error {
	if !viewerOf(ctx).Kids {
		return nil
	}
	adult, err := s.st.GroupAdult(ctx, groupKey)
	if err != nil {
		return err
	}
	if adult {
		return store.ErrNotFound
	}
	return nil
}
