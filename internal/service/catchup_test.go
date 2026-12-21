package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/silirim/vodmax/internal/playlist/xtream"
)

// "Start over" of a programme on air: each opening asks the archive up to
// the moment it is made, so going on from where the first one ended
// gets what aired meanwhile.
func TestCatchupOnAirAsksUpToNow(t *testing.T) {
	s, sub := oneConnectionService(t)
	ff := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(ff, []byte("#!/bin/sh\nprintf 'ftypisom'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.SetFFmpeg(ff, "")
	client, err := xtream.New("http://panel.invalid", "u", "p", http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-30 * time.Minute)
	sess := &vodSession{id: "sessdddd", viewer: "salotto-tv-01", media: "catchup", subID: sub, mode: "remux",
		internal: "tokendddd", expires: time.Now().Add(time.Hour),
		catchup: &catchupInfo{client: client, streamID: "101", start: start, stop: start.Add(time.Hour), loc: time.UTC},
		probe:   &probeResult{VideoCodec: "h264", Audio: []Track{}, Subtitles: []Track{}}}
	s.addVODSession(sess)
	for _, c := range []struct {
		at   float64
		want string // minutes asked
	}{{0, "/31/"}, {20 * 60, "/11/"}} {
		st, err := s.OpenRemux(context.Background(), sess.id, c.at, false, -1, -1, false)
		if err != nil {
			t.Fatal(err)
		}
		st.Close()
		s.vod.mu.Lock()
		url := sess.url
		s.vod.mu.Unlock()
		if !strings.Contains(url, "/timeshift/u/p"+c.want) {
			t.Errorf("at %v s: archive asked %s, want minutes %s", c.at, url, c.want)
		}
	}
}

// In the browser a catch-up is MPEG-TS for mpegts.js, sent at playing
// speed after the skipped seconds; the Android player keeps the MP4.
func TestCatchupRemuxTS(t *testing.T) {
	s, sub := oneConnectionService(t)
	dir := t.TempDir()
	ff, argsFile := filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "args")
	if err := os.WriteFile(ff, []byte("#!/bin/sh\necho \"$*\" > "+argsFile+"\nprintf 'GGGGGGGG'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.SetFFmpeg(ff, "")
	client, err := xtream.New("http://panel.invalid", "u", "p", http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-30 * time.Minute)
	sess := &vodSession{id: "sessffff", viewer: "salotto-tv-01", media: "catchup", subID: sub, mode: "remux",
		internal: "tokenffff", expires: time.Now().Add(time.Hour),
		catchup: &catchupInfo{client: client, streamID: "101", start: start, stop: start.Add(time.Hour), loc: time.UTC},
		probe:   &probeResult{VideoCodec: "h264", Audio: []Track{}, Subtitles: []Track{}}}
	s.addVODSession(sess)
	for _, c := range []struct {
		ts          bool
		ctype       string
		want, avoid []string
	}{
		{true, "video/mp2t", []string{"-readrate 1 -readrate_initial_burst 45 -i ", "-ss 15.0", "-c:v copy", "-f mpegts pipe:1"}, []string{"empty_moov"}},
		{false, "video/mp4", []string{"-ss 15.0", "-c:v copy", "-f mp4 -movflags frag_keyframe+empty_moov+default_base_moof pipe:1"}, []string{"-readrate", "mpegts pipe:1"}},
	} {
		st, err := s.OpenRemux(context.Background(), sess.id, 75, false, -1, -1, c.ts)
		if err != nil {
			t.Fatal(err)
		}
		st.Close()
		raw, err := os.ReadFile(argsFile)
		if err != nil {
			t.Fatal(err)
		}
		args := string(raw)
		if st.ContentType != c.ctype {
			t.Errorf("ts %v: content type %q", c.ts, st.ContentType)
		}
		for _, w := range c.want {
			if !strings.Contains(args, w) {
				t.Errorf("ts %v: %q missing in %s", c.ts, w, args)
			}
		}
		for _, a := range c.avoid {
			if strings.Contains(args, a) {
				t.Errorf("ts %v: %q in %s", c.ts, a, args)
			}
		}
	}
}

// Without ffmpeg (the Android app on its own) the archive goes to the
// app's player as it is, from the second asked.
func TestCatchupWithoutFFmpeg(t *testing.T) {
	s, sub := oneConnectionService(t)
	s.SetFFmpeg(filepath.Join(t.TempDir(), "none"), "")
	asked := make(chan string, 1)
	archive := []byte("GTSDATA") // no clock to skip by
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Path
		w.Write(archive)
	}))
	defer panel.Close()
	client, err := xtream.New(panel.URL, "u", "p", http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-30 * time.Minute)
	sess := &vodSession{id: "sessgggg", viewer: "salotto-tv-01", media: "catchup", subID: sub, mode: "remux",
		internal: "tokengggg", expires: time.Now().Add(time.Hour),
		catchup: &catchupInfo{client: client, streamID: "101", start: start, stop: start.Add(time.Hour), loc: time.UTC},
		probe:   &probeResult{VideoCodec: "h264", Audio: []Track{}, Subtitles: []Track{}}}
	s.addVODSession(sess)
	st, err := s.OpenRemux(context.Background(), sess.id, 20*60+15, false, -1, -1, false)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(st)
	st.Close()
	if string(body) != "GTSDATA" || st.ContentType != "video/mp2t" {
		t.Errorf("got %q, %s", body, st.ContentType)
	}
	if path := <-asked; !strings.Contains(path, "/timeshift/u/p/11/") {
		t.Errorf("archive asked %s, want 11 minutes", path)
	}
	archive = clockTS(5000, 20)
	st, err = s.OpenRemux(context.Background(), sess.id, 20*60+15, false, -1, -1, false)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(st)
	st.Close()
	if !bytes.Equal(body, archive[15*30*188:]) {
		t.Errorf("%d bytes from second 15, want %d", len(body), 5*30*188)
	}
}

// A conversion replaced while it starts says so (410), not "conversion
// failed" (500).
func TestRemuxReplacedWhileStarting(t *testing.T) {
	s, _ := oneConnectionService(t)
	ff := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(ff, []byte("#!/bin/sh\nexec sleep 10\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.SetFFmpeg(ff, "")
	ctx, cancel := context.WithCancelCause(context.Background())
	time.AfterFunc(300*time.Millisecond, func() { cancel(ErrReplaced) })
	if _, err := s.startRemux(ctx, nil, nil, TranscodeSettings{}, true); !errors.Is(err, ErrReplaced) {
		t.Fatalf("got %v", err)
	}
}

// The browser's MPEG-TS catch-up is offered only with an ffmpeg that can
// pace it (6.1 and later); 5.1 (Debian 12) refuses the option.
func TestPacedRemux(t *testing.T) {
	s := &Service{}
	for _, c := range []struct {
		help string
		want bool
	}{
		{"-readrate speed  read input at specified rate\n-readrate_initial_burst seconds  The initial amount of input to burst read\n", true},
		{"-readrate speed  read input at specified rate\n", false},
	} {
		ff := filepath.Join(t.TempDir(), "ffmpeg")
		if err := os.WriteFile(ff, []byte("#!/bin/sh\nprintf '%s' '"+c.help+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		s.SetFFmpeg(ff, "")
		if got := s.pacedRemux(); got != c.want {
			t.Errorf("%q: got %v", c.help, got)
		}
	}
	s.SetFFmpeg(filepath.Join(t.TempDir(), "none"), "")
	if s.pacedRemux() {
		t.Error("no ffmpeg: paced")
	}
}

// ffmpeg does not change while the server runs: its answer is kept until
// SetFFmpeg, but a probe that failed is asked again.
func TestPacedRemuxKept(t *testing.T) {
	s := &Service{}
	ff := filepath.Join(t.TempDir(), "ffmpeg")
	s.SetFFmpeg(ff, "")
	if s.pacedRemux() {
		t.Fatal("no ffmpeg: paced")
	}
	if err := os.WriteFile(ff, []byte("#!/bin/sh\nprintf '%s\\n' '-readrate_initial_burst seconds'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !s.pacedRemux() {
		t.Fatal("the failed probe was kept")
	}
	os.Remove(ff)
	if !s.pacedRemux() {
		t.Fatal("ffmpeg asked again")
	}
	s.SetFFmpeg(ff, "")
	if s.pacedRemux() {
		t.Fatal("answer kept after SetFFmpeg")
	}
}

// clockTS is MPEG-TS with a clock packet every 0.1 s from clock start
// (ticks, 33 bits), each followed by two packets of picture; byte 20 on
// holds the packet's number.
func clockTS(start int64, seconds int) []byte {
	var out []byte
	packet := func(n int, clock int64) {
		p := make([]byte, 188)
		p[0], p[1], p[2], p[3] = 0x47, 1, 0, 0x10
		if clock >= 0 {
			p[3], p[4], p[5] = 0x30, 7, 0x10
			p[6], p[7], p[8], p[9], p[10] = byte(clock>>25), byte(clock>>17), byte(clock>>9), byte(clock>>1), byte(clock<<7)
		}
		binary.BigEndian.PutUint32(p[20:], uint32(n))
		out = append(out, p...)
	}
	for i := range seconds * 10 {
		packet(i*3, (start+int64(i)*tsClockRate/10)&(1<<33-1))
		packet(i*3+1, -1)
		packet(i*3+2, -1)
	}
	return out
}

// Without ffmpeg the seconds after the minute are skipped by reading, on
// the stream's clock; a stream it cannot measure goes on as it is.
func TestTSSkip(t *testing.T) {
	const at = 300 * 188 // 10 s: 30 packets a second
	steady := clockTS(5000, 20)
	wrap := clockTS(1<<33-3*tsClockRate, 20) // the clock starts again after 3 s
	back := append(clockTS(900*tsClockRate, 4), clockTS(5000, 20)...)
	noClock := bytes.Repeat(append([]byte{0x47, 1, 0, 0x10}, make([]byte, 184)...), 30000)
	short := clockTS(5000, 4)
	for _, c := range []struct {
		name     string
		in, want []byte
	}{
		{"steady", steady, steady[at:]},
		{"clock wraps", wrap, wrap[at:]},
		{"starts inside a packet", steady[100:], steady[at+3*188:]}, // the first clock is lost: from the second
		{"cut in the archive", back, back[4*30*188:]},
		{"no clock", noClock, noClock},
		{"not TS", []byte("GTSDATA"), []byte("GTSDATA")},
		{"empty", nil, nil},
	} {
		for _, size := range []int{1000, 64 << 10} {
			got, err := io.ReadAll(&tsSkip{ReadCloser: io.NopCloser(pieces{bytes.NewReader(c.in), size}), ticks: 10 * tsClockRate})
			if err != nil || !bytes.Equal(got, c.want) {
				t.Errorf("%s, read by %d: %d bytes %v, want %d", c.name, size, len(got), err, len(c.want))
			}
		}
	}
	// Shorter than the skip: its last packets, not an empty answer.
	got, err := io.ReadAll(&tsSkip{ReadCloser: io.NopCloser(pieces{bytes.NewReader(short), 1000}), ticks: 10 * tsClockRate})
	if err != nil || len(got) == 0 || !bytes.HasSuffix(short, got) || len(got) > 2000 {
		t.Errorf("short: %d bytes %v", len(got), err)
	}
}

// pieces reads at most n bytes at a time.
type pieces struct {
	r io.Reader
	n int
}

func (p pieces) Read(b []byte) (int, error) { return p.r.Read(b[:min(len(b), p.n)]) }

// The time zone kept for a subscription goes with its server: changed or
// deleted, the next archive asks the zone again.
func TestServerZoneFollowsTheSubscription(t *testing.T) {
	s, _ := oneConnectionService(t)
	ctx := context.Background()
	panel := func(zone string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"user_info":{"auth":1,"status":"Active"},"server_info":{"timezone":%q}}`, zone)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	rome, york := panel("Europe/Rome"), panel("America/New_York")
	zone := func(id int64, srv *httptest.Server) string {
		t.Helper()
		c, err := xtream.New(srv.URL, "u", "p", http.DefaultClient)
		if err != nil {
			t.Fatal(err)
		}
		loc, err := s.serverZone(ctx, id, c)
		if err != nil {
			t.Fatal(err)
		}
		return loc.String()
	}
	vpns, err := s.st.VPNs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.AddSubscription(ctx, SubscriptionInput{Name: "A", Kind: "xtream", VPNID: vpns[0].ID, Server: rome.URL, Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if z := zone(id, rome); z != "Europe/Rome" {
		t.Fatalf("zone %s", z)
	}
	if err := s.UpdateSubscription(ctx, id, SubscriptionPatch{Server: &york.URL}); err != nil {
		t.Fatal(err)
	}
	if z := zone(id, york); z != "America/New_York" {
		t.Errorf("after the new server: %s", z)
	}
	if err := s.DeleteSubscription(ctx, id); err != nil {
		t.Fatal(err)
	}
	if z := zone(id, rome); z != "Europe/Rome" {
		t.Errorf("after the deletion: %s", z)
	}
}
