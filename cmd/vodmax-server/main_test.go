package main

import (
	"testing"
	"time"
)

// The app passes the device's zone: local times follow it.
func TestSetZone(t *testing.T) {
	was := time.Local
	defer func() { time.Local = was }()
	time.Local = time.UTC // as Go starts on Android
	noon := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	if err := setZone("America/New_York"); err != nil {
		t.Fatal(err)
	}
	if h := noon.Local().Hour(); h != 7 {
		t.Fatalf("local hour %d, want 7", h)
	}
	// None, or one Go does not know: the zone stays.
	if err := setZone(""); err != nil {
		t.Fatal(err)
	}
	if err := setZone("GMT+01:00"); err == nil {
		t.Fatal("unknown zone accepted")
	}
	if h := noon.Local().Hour(); h != 7 {
		t.Fatalf("local hour %d after an unknown zone, want 7", h)
	}
}
