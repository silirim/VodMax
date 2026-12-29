package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A profile limited to the server's disk: sees and plays what is downloaded,
// and nothing it asks for reaches the provider.
func TestProfileOnlyDownloads(t *testing.T) {
	e, p := tvSetup(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := e.svc.StartDownloads(ctx, t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	remote := strconv.FormatInt(findItem(t, e, "movie", "1408"), 10) // the provider's version
	series := strconv.FormatInt(findItem(t, e, "series", "twin"), 10)
	channel := strconv.FormatInt(channels(t, e, "")[0].ID, 10)
	var eps []struct{ ID int64 }
	_, body := e.do(t, "GET", "/api/v1/series/"+series+"/episodes", nil, true)
	if json.Unmarshal(body, &eps) != nil || len(eps) == 0 {
		t.Fatalf("episodes: %s", body)
	}
	episode := strconv.FormatInt(eps[0].ID, 10)

	e.do(t, "PATCH", "/api/v1/profiles/1", map[string]any{"pin": "9753"}, true)
	if code, _ := e.do(t, "POST", "/api/v1/profiles", map[string]any{"name": "Capo", "kind": "admin", "pin": "1234", "local_only": true}, true); code != 400 {
		t.Fatalf("limited admin accepted: %d", code)
	}
	code, body := e.do(t, "POST", "/api/v1/profiles", map[string]any{"name": "Ospite", "local_only": true}, true)
	var made struct{ ID int64 }
	if code != 201 || json.Unmarshal(body, &made) != nil {
		t.Fatalf("profile: %d %s", code, body)
	}
	if code, _ := e.do(t, "PATCH", "/api/v1/profiles/"+strconv.FormatInt(made.ID, 10), map[string]any{"kind": "admin", "pin": "1234"}, true); code != 400 {
		t.Fatalf("limited profile made admin: %d", code)
	}
	device := pair(t, e, "Tablet", nil)
	_, profile := selectProfile(t, e, device, made.ID, "")
	get := func(path string) string {
		t.Helper()
		code, body := e.call(t, "GET", path, nil, device, profile)
		if code != 200 {
			t.Fatalf("%s: %d %s", path, code, body)
		}
		return string(body)
	}
	if !strings.Contains(get("/api/v1/me"), `"local_only":true`) {
		t.Fatal("the client is not told")
	}

	type page struct {
		Items []struct {
			ID           int64 `json:"id"`
			Subscription int64 `json:"subscription_id"`
			Versions     int   `json:"variant_count"`
		} `json:"items"`
	}
	titles := func(kind, query string) (p page) {
		t.Helper()
		json.Unmarshal([]byte(get("/api/v1/catalog/"+kind+"?all=true&"+query)), &p)
		return p
	}
	// Nothing downloaded: nothing at all.
	if n := len(titles("movie", "").Items) + len(titles("series", "").Items); n != 0 {
		t.Fatalf("%d titles before any download", n)
	}
	e.do(t, "POST", "/api/v1/downloads", map[string]any{"media": "movie", "id": json.Number(remote)}, true)
	waitDownloads(t, e, 1)
	var film page
	for deadline := time.Now().Add(10 * time.Second); len(film.Items) == 0; time.Sleep(50 * time.Millisecond) {
		if film = titles("movie", ""); time.Now().After(deadline) {
			t.Fatal("the downloaded film does not appear")
		}
	}
	if len(film.Items) != 1 || film.Items[0].Subscription == 1 || film.Items[0].Versions != 1 {
		t.Fatalf("film: %+v", film)
	}
	local := strconv.FormatInt(film.Items[0].ID, 10)
	for _, q := range []string{"q=1408", "sort=recent", "sort=rating"} {
		if got := titles("movie", q); len(got.Items) != 1 || got.Items[0].ID != film.Items[0].ID {
			t.Fatalf("%s: %+v", q, got)
		}
	}

	p.mu.Lock()
	before := p.requests
	p.mu.Unlock()
	for path, want := range map[string]string{
		"/api/v1/tv/channels":                 "[]",
		"/api/v1/guide":                       "[]",
		"/api/v1/browse/live/categories":      "[]",
		"/api/v1/browse/series/categories":    "[]",
		"/api/v1/items/" + local + "/similar": "[]",
	} {
		if got := strings.TrimSpace(get(path)); got != want {
			t.Errorf("%s: %s", path, got)
		}
	}
	var versions []struct{ ID int64 }
	if json.Unmarshal([]byte(get("/api/v1/items/"+local+"/variants")), &versions); len(versions) != 1 {
		t.Errorf("versions: %+v", versions)
	}
	viewer := map[string]any{"viewer": "tablet-0001", "force": true}
	now := time.Now().Unix()
	for _, r := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"POST", "/api/v1/live/" + channel + "/ticket", map[string]any{"viewer": "tablet-0001"}, 404},
		{"POST", "/api/v1/catchup/" + channel + "/session", map[string]any{"viewer": "tablet-0001", "start": now - 7200, "stop": now - 3600}, 404},
		{"POST", "/api/v1/vod/movie/" + remote + "/session", viewer, 404},
		{"POST", "/api/v1/vod/episode/" + episode + "/session", viewer, 404},
		{"GET", "/api/v1/items/" + remote + "/details", nil, 404},
		{"GET", "/api/v1/items/" + remote + "/variants", nil, 404},
		{"GET", "/api/v1/series/" + series + "/episodes", nil, 404},
		{"PUT", "/api/v1/mylist/" + remote, map[string]bool{"on": true}, 404},
		{"POST", "/api/v1/downloads", map[string]any{"media": "movie", "id": json.Number(remote)}, 403},
		{"DELETE", "/api/v1/downloads/1", nil, 403},
		{"POST", "/api/v1/recordings", map[string]any{"channel_id": json.Number(channel), "start": now, "stop": now + 60}, 403},
		{"GET", "/api/v1/recordings", nil, 200},
		// What is on disk plays, is remembered and goes on the list.
		{"POST", "/api/v1/vod/movie/" + local + "/session", map[string]any{"viewer": "tablet-0001", "mode": "direct"}, 200},
		{"PUT", "/api/v1/progress/movie/" + local, map[string]int{"position": 600, "duration": 6000}, 200},
		{"PUT", "/api/v1/mylist/" + local, map[string]bool{"on": true}, 200},
	} {
		if code, body := e.call(t, r.method, r.path, r.body, device, profile); code != r.want {
			t.Errorf("%s %s: %d instead of %d: %s", r.method, r.path, code, r.want, body)
		}
	}
	// With timeshift on or off, a channel does not open.
	if code, _ := e.call(t, "POST", "/api/v1/live/"+channel+"/timeshift", viewer, device, profile); code != 404 && code != 503 {
		t.Errorf("timeshift: %d", code)
	}
	for _, path := range []string{"/api/v1/continue", "/api/v1/mylist"} {
		if got := get(path); !strings.Contains(got, "1408") {
			t.Errorf("%s: %s", path, got)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.requests != before {
		t.Errorf("%d requests reached the provider", p.requests-before)
	}
}

// The file of an adult title is as hidden from kids as the provider's title,
// also once the provider is gone; correcting the category shows it again.
func TestKidsDoNotSeeAdultFilesOnDisk(t *testing.T) {
	e, _ := tvSetup(t)
	adult := func(on bool) {
		t.Helper()
		for _, c := range []string{"10", "11"} {
			if code, body := e.do(t, "PUT", "/api/v1/subscriptions/1/categories/movie/"+c, map[string]any{"adult": on}, true); code != 200 && code != 204 {
				t.Fatalf("category: %d %s", code, body)
			}
		}
	}
	adult(true) // and left out of the catalog, as by default
	dir := t.TempDir()
	put(t, dir, "1408 (2007)/1408 (2007).mp4", fakeFilm)
	put(t, dir, "Vacanze (2019)/Vacanze (2019).mp4", fakeFilm)
	if code, body := e.do(t, "POST", "/api/v1/subscriptions", map[string]any{"name": "Film", "kind": "local", "path": dir, "content": "movie"}, true); code != 201 {
		t.Fatalf("collection: %d %s", code, body)
	}
	scan := func() { e.do(t, "POST", "/api/v1/subscriptions/2/sync?wait=true", nil, true) }
	scan()
	film := strconv.FormatInt(findItem(t, e, "movie", "1408"), 10)

	e.do(t, "PATCH", "/api/v1/profiles/1", map[string]any{"pin": "9753"}, true)
	device := pair(t, e, "Tablet", nil)
	var kids []string
	for _, limited := range []bool{false, true} {
		_, body := e.do(t, "POST", "/api/v1/profiles", map[string]any{"name": "Bimbi " + strconv.FormatBool(limited), "kind": "kids", "local_only": limited}, true)
		var made struct{ ID int64 }
		json.Unmarshal(body, &made)
		_, token := selectProfile(t, e, device, made.ID, "")
		kids = append(kids, token)
	}
	check := func(when string, shown bool) {
		t.Helper()
		for i, kid := range kids {
			_, body := e.call(t, "GET", "/api/v1/catalog/movie", nil, device, kid)
			code, _ := e.call(t, "POST", "/api/v1/vod/movie/"+film+"/session", map[string]any{"viewer": "tablet-0001", "mode": "direct"}, device, kid)
			if strings.Contains(string(body), "1408") != shown || (code == 200) != shown || !strings.Contains(string(body), "Vacanze") {
				t.Errorf("%s, profile %d: play %d, list %s", when, i, code, body)
			}
		}
	}
	check("adult", false)
	adult(false)
	check("category corrected", true)
	adult(true)
	if code, body := e.do(t, "DELETE", "/api/v1/subscriptions/1", nil, true); code != 204 {
		t.Fatalf("delete: %d %s", code, body)
	}
	scan()
	check("provider gone", false)
	// The admin's word on the whole collection wins.
	e.do(t, "PUT", "/api/v1/subscriptions/2/categories/movie/local", map[string]any{"adult": false}, true)
	check("collection allowed by hand", true)
}
