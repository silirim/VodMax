package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/silirim/vodmax/internal/store"
)

func localCollection(t *testing.T, s *Service, content string, files int) int64 {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Serie")
	os.MkdirAll(filepath.Join(dir, "Casa"), 0o755)
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, "Casa", fmt.Sprintf("Casa S01E%02d.mkv", i+1)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	id, err := s.AddSubscription(context.Background(), SubscriptionInput{Name: "Casa", Kind: "local", Path: dir, Content: content})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sync(context.Background(), id, false); err != nil {
		t.Fatal(err)
	}
	return id
}

// A series folder added as films by mistake: once corrected the films go,
// however many they were.
func TestLocalContentChanged(t *testing.T) {
	ctx := context.Background()
	s, _ := linkService(t)
	id := localCollection(t, s, "movie", 60)
	content := "series"
	if err := s.UpdateSubscription(ctx, id, SubscriptionPatch{Content: &content}); err != nil {
		t.Fatal(err)
	}
	res, err := s.Sync(ctx, id, false)
	if err != nil || res.Removed != 60 {
		t.Fatalf("sync: %+v %v", res, err)
	}
	if c, err := s.st.Counts(ctx, id); err != nil || c["movie"] != 0 || c["series"] != 1 {
		t.Fatalf("catalog: %v %v", c, err)
	}
}

// The progress in a backup comes back with the collection's own sync, with
// no provider to do it.
func TestLocalSyncAttachesRestoredProgress(t *testing.T) {
	ctx := context.Background()
	s, vpnID := linkService(t)
	if err := s.st.DeleteVPN(ctx, vpnID); err != nil { // its config is not sealed: not for a backup
		t.Fatal(err)
	}
	id := localCollection(t, s, "movie", 1)
	film := func() int64 {
		ids, _ := s.st.ItemIDs(ctx, id, "movie")
		return ids["Casa/Casa S01E01.mkv"]
	}
	if _, err := s.st.SaveProgress(ctx, 1, "movie", film(), 600, 6000); err != nil {
		t.Fatal(err)
	}
	data, err := s.ExportBackup(ctx, "una password lunga")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreBackup(ctx, data, "una password lunga"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) { // synced in the background
		if p, _ := s.st.GetProgress(ctx, 1, "movie", film()); p != nil && p.Position == 600 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("progress not restored")
		}
	}
	waitView(t, s, func(v SubscriptionView) bool { return !v.Syncing })
}

// A download of a deleted subscription is stopped and cannot be resumed.
func TestDownloadOfDeletedSubscription(t *testing.T) {
	ctx := context.Background()
	s, _ := linkService(t)
	sub := localCollection(t, s, "movie", 1)
	id, _, err := s.st.AddDownload(ctx, store.Download{Media: "movie", MediaID: 1, SubscriptionID: sub, SourceID: "1", Path: "Movies/a.mkv", Meta: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	s.dl.active = &activeDownload{id: id, subID: sub, cancel: cancel}
	if err := s.DeleteSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	if run.Err() == nil {
		t.Error("the running download goes on")
	}
	if err := s.ResumeDownload(ctx, id); err == nil {
		t.Error("resumed without a subscription")
	}
	d, err := s.st.Download(ctx, id)
	if err != nil || d.Status != "failed" || TranslateText("en", d.Error) == d.Error {
		t.Errorf("download: %+v %v", d, err)
	}
}
