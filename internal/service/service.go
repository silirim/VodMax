// Package service ties together storage, encrypted secrets, the internal
// VPN tunnels and catalog synchronisation.
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/silirim/vodmax/internal/catalog"
	"github.com/silirim/vodmax/internal/playlist/m3u"
	"github.com/silirim/vodmax/internal/playlist/stalker"
	"github.com/silirim/vodmax/internal/playlist/xtream"
	"github.com/silirim/vodmax/internal/provider"
	"github.com/silirim/vodmax/internal/secret"
	"github.com/silirim/vodmax/internal/store"
	"github.com/silirim/vodmax/internal/vpn"
)

// Tunnel is the part of *vpn.Tunnel the service needs.
type Tunnel interface {
	provider.Dialer
	Status() vpn.Status
	Close()
}

// StartTunnel brings a tunnel up; replaced in tests.
type StartTunnel func(ctx context.Context, cfg *vpn.Config) (Tunnel, error)

// Service is safe for concurrent use.
type Service struct {
	st    *store.Store
	box   *secret.Box
	start StartTunnel
	// life ends when the process stops (StartMaintenance); set once in New,
	// since goroutines started before StartMaintenance may read it.
	life    context.Context
	endLife context.CancelFunc

	mu      sync.Mutex
	tunnels map[int64]Tunnel
	syncs   map[int64]*syncState
	vpnOff  map[int64]bool // disconnected by the user

	selMu  sync.Mutex // serialises selection recomputation
	live   liveState
	conns  connManager
	images imageState
	vod    vodState
	rec    recorderState
	maint  maintenanceState
	auth   authState
	meta   metaState
	trend  trendingCache
	ts     timeshiftState
	cu     catchupState
	upd    updateState
	dl     downloadState
	sso    ssoState
	asst   assistantState

	stalkerTokens sync.Map // subscription id → portal session
}

func New(st *store.Store, box *secret.Box, start StartTunnel) *Service {
	if start == nil {
		start = func(ctx context.Context, cfg *vpn.Config) (Tunnel, error) { return vpn.Start(ctx, cfg, nil) }
	}
	life, endLife := context.WithCancel(context.Background())
	return &Service{st: st, box: box, start: start, life: life, endLife: endLife, tunnels: map[int64]Tunnel{}, syncs: map[int64]*syncState{}, vpnOff: map[int64]bool{},
		maint: maintenanceState{vpn: map[int64]*vpnHealth{}, guideErr: map[int64]string{}, guideRetry: map[int64]time.Time{}}}
}

// Close shuts every tunnel down.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, t := range s.tunnels {
		t.Close()
		delete(s.tunnels, id)
	}
}

// ErrInvalid wraps user input errors (HTTP 400). The format and its
// arguments are kept to show the message in another language.
type ErrInvalid struct {
	Msg    string
	format string
	args   []any
}

func (e ErrInvalid) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return ErrInvalid{Msg: fmt.Sprintf(format, args...), format: format, args: args}
}

// Invalid is invalid for other packages (the API).
func Invalid(format string, args ...any) error { return invalid(format, args...) }

// ---- VPN ----

// VPNView is a VPN connection as shown to the user.
type VPNView struct {
	store.VPN
	Endpoint string     `json:"endpoint"`
	Running  bool       `json:"running"`
	Status   vpn.Status `json:"status"`
	Health   *VPNHealth `json:"health,omitempty"`
}

func vpnOwner(id int64) string { return fmt.Sprintf("vpn:%d", id) }

// AddVPN validates a wg-quick configuration and stores it encrypted.
func (s *Service) AddVPN(ctx context.Context, name, conf string) (int64, error) {
	return s.AddVPNKind(ctx, name, "wireguard", conf)
}

// AddVPNKind adds a connection: "wireguard" (an internal tunnel from a
// wg-quick configuration) or "system" (the user runs a VPN outside
// VodMax, on the device or the router: VodMax uses the normal network and
// cannot check that it really goes through a VPN).
func (s *Service) AddVPNKind(ctx context.Context, name, kind, conf string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return 0, invalid("nome della VPN obbligatorio (max 80 caratteri)")
	}
	switch kind {
	case "", "wireguard":
		kind = "wireguard"
		if _, err := vpn.ParseConfig(strings.NewReader(conf)); err != nil {
			return 0, invalid("configurazione WireGuard non valida: %v", err)
		}
	case "system":
		conf = ""
	default:
		return 0, invalid("tipo di VPN non valido: wireguard o system")
	}
	return s.st.AddVPN(ctx, name, kind, func(id int64) []byte { return s.box.Seal([]byte(conf), vpnOwner(id)) })
}

func (s *Service) vpnConfig(ctx context.Context, id int64) (*vpn.Config, error) {
	v, err := s.st.VPN(ctx, id)
	if err != nil {
		return nil, err
	}
	raw, err := s.box.Open(v.Config, vpnOwner(id))
	if err != nil {
		return nil, err
	}
	return vpn.ParseConfig(bytes.NewReader(raw))
}

func (s *Service) VPNs(ctx context.Context) ([]VPNView, error) {
	list, err := s.st.VPNs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]VPNView, 0, len(list))
	for _, v := range list {
		view := VPNView{VPN: v}
		if v.Kind == "system" {
			view.Endpoint = "VPN esterna (rete del sistema)"
		} else if cfg, err := s.vpnConfig(ctx, v.ID); err == nil {
			view.Endpoint = cfg.Endpoint
		}
		s.mu.Lock()
		if h := s.maint.vpn[v.ID]; h != nil {
			c := h.VPNHealth
			view.Health = &c
		}
		if t := s.tunnels[v.ID]; t != nil && t.Up() {
			view.Running, view.Status = true, t.Status()
		}
		s.mu.Unlock()
		out = append(out, view)
	}
	return out, nil
}

// ConnectVPN starts (or returns) the tunnel and waits for a handshake.
func (s *Service) ConnectVPN(ctx context.Context, id int64) (vpn.Status, error) {
	s.mu.Lock()
	delete(s.vpnOff, id)
	s.mu.Unlock()
	t, err := s.tunnel(ctx, id)
	if err != nil {
		return vpn.Status{}, err
	}
	for {
		if st := t.Status(); st.Connected {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return t.Status(), errors.New("nessun handshake con il server VPN")
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// DisconnectVPN closes the tunnel at the user's request; subscriptions
// using it stop at once and the watchdog leaves it down until the user
// connects it again (or a subscription needs it).
func (s *Service) DisconnectVPN(id int64) {
	s.mu.Lock()
	s.vpnOff[id] = true
	s.mu.Unlock()
	s.closeTunnel(id)
}

func (s *Service) closeTunnel(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.tunnels[id]; t != nil {
		t.Close()
		delete(s.tunnels, id)
	}
}

func (s *Service) DeleteVPN(ctx context.Context, id int64) error {
	if err := s.st.DeleteVPN(ctx, id); err != nil {
		return err
	}
	s.closeTunnel(id)
	return nil
}

func (s *Service) tunnel(ctx context.Context, id int64) (Tunnel, error) {
	s.mu.Lock()
	t := s.tunnels[id]
	s.mu.Unlock()
	if t != nil && t.Up() {
		return t, nil
	}
	// A subscription without a VPN: the normal network, only when the
	// person chose so; otherwise it waits for one.
	if id == 0 {
		n, err := s.ProviderNetwork(ctx)
		if err != nil {
			return nil, err
		}
		if n.VPNOnly {
			return nil, errVPNOnly
		}
		return systemNetwork{}, nil
	}
	if v, err := s.st.VPN(ctx, id); err != nil {
		return nil, err
	} else if v.Kind == "system" {
		t = systemNetwork{}
	} else {
		cfg, err := s.vpnConfig(ctx, id)
		if err != nil {
			return nil, err
		}
		if t, err = s.start(ctx, cfg); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.tunnels[id]; old != nil && old.Up() {
		t.Close() // another caller won the race
		return old, nil
	}
	s.tunnels[id] = t
	return t, nil
}

// ---- Subscriptions ----

// SubscriptionInput is what the user submits. Password and URL are secrets.
type SubscriptionInput struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	VPNID    int64  `json:"vpn_id"`
	Server   string `json:"server,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	URL      string `json:"url,omitempty"`
	MAC      string `json:"mac,omitempty"`
	// Local collection: the folder and what it holds (movie or series).
	Path    string `json:"path,omitempty"`
	Content string `json:"content,omitempty"`
}

type xtreamSettings struct {
	Server   string `json:"server"`
	Username string `json:"username"`
}

type subscriptionSecret struct {
	Password string `json:"password,omitempty"`
	URL      string `json:"url,omitempty"`
	MAC      string `json:"mac,omitempty"` // Stalker portal
}

func subOwner(id int64) string { return fmt.Sprintf("subscription:%d", id) }

func (s *Service) AddSubscription(ctx context.Context, in SubscriptionInput) (int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 80 {
		return 0, invalid("nome dell'abbonamento obbligatorio (max 80 caratteri)")
	}
	if in.Kind == "local" {
		set, err := checkLocal(in.Path, in.Content)
		if err != nil {
			return 0, err
		}
		rawSettings, _ := json.Marshal(set)
		return s.st.AddSubscription(ctx, store.Subscription{Name: in.Name, Kind: "local", Settings: rawSettings},
			func(id int64) []byte { return s.box.Seal([]byte("{}"), subOwner(id)) })
	}
	if err := s.checkSubscriptionVPN(ctx, in.VPNID); err != nil {
		return 0, err
	}
	if in.Kind == "m3u" {
		if server, user, pass, ok := xtreamLink(in.URL); ok {
			in.Kind, in.Server, in.Username, in.Password, in.URL = "xtream", server, user, pass, ""
		}
	}
	// The provider's full link pasted as the server: its user and password
	// win over the fields, since the link was the last thing given.
	if in.Kind == "xtream" {
		if server, user, pass, ok := xtreamLink(in.Server); ok {
			in.Server, in.Username, in.Password = server, user, pass
		}
	}
	var settings any
	var sec subscriptionSecret
	switch in.Kind {
	case "xtream":
		if err := noCredentialsIn(in.Server); err != nil {
			return 0, err
		}
		if _, err := xtream.New(in.Server, in.Username, in.Password, nil); err != nil {
			return 0, invalid("%v", err)
		}
		settings = xtreamSettings{Server: strings.TrimSpace(in.Server), Username: in.Username}
		sec.Password = in.Password
	case "m3u":
		u, err := url.Parse(strings.TrimSpace(in.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return 0, invalid("URL della playlist non valido (atteso http:// o https://)")
		}
		if err := noMaskIn(u); err != nil {
			return 0, err
		}
		if _, _, err := cloudLink(u.String()); err != nil {
			return 0, err
		}
		settings = m3uSettings{Host: u.Hostname()}
		sec.URL = u.String()
	case "stalker":
		mac, err := stalker.NormalizeMAC(in.MAC)
		if err == nil {
			err = noCredentialsIn(in.Server)
		}
		if err == nil {
			_, err = stalker.New(in.Server, mac, nil)
		}
		if err != nil {
			return 0, invalid("%v", err)
		}
		settings = xtreamSettings{Server: strings.TrimSpace(in.Server)}
		sec.MAC = mac
	default:
		return 0, invalid("tipo di abbonamento non valido: usa xtream, m3u o stalker")
	}
	rawSettings, _ := json.Marshal(settings)
	rawSecret, _ := json.Marshal(sec)
	return s.st.AddSubscription(ctx, store.Subscription{Name: in.Name, Kind: in.Kind, VPNID: in.VPNID, Settings: rawSettings},
		func(id int64) []byte { return s.box.Seal(rawSecret, subOwner(id)) })
}

// SubscriptionPatch changes an existing subscription; nil fields are kept.
// Secrets are never returned: an empty password or URL keeps the stored one.
type SubscriptionPatch struct {
	Name     *string `json:"name"`
	VPNID    *int64  `json:"vpn_id"`
	Server   *string `json:"server"`
	Username *string `json:"username"`
	Password *string `json:"password"`
	URL      *string `json:"url"`
	MAC      *string `json:"mac"`
	Path     *string `json:"path"`
	Content  *string `json:"content"`
}

func (s *Service) UpdateSubscription(ctx context.Context, id int64, p SubscriptionPatch) error {
	sub, err := s.st.Subscription(ctx, id)
	if err != nil {
		return err
	}
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if n == "" || utf8.RuneCountInString(n) > 80 {
			return invalid("nome dell'abbonamento obbligatorio (max 80 caratteri)")
		}
		p.Name = &n
	}
	if sub.Kind == "local" {
		var set localSettings
		json.Unmarshal(sub.Settings, &set)
		if p.Path != nil {
			set.Path = *p.Path
		}
		if p.Content != nil {
			set.Content = *p.Content
		}
		set, err := checkLocal(set.Path, set.Content)
		if err != nil {
			return err
		}
		settings, _ := json.Marshal(set)
		return s.st.UpdateSubscription(ctx, id, p.Name, nil, nil, settings, nil)
	}
	if p.VPNID != nil {
		if err := s.checkSubscriptionVPN(ctx, *p.VPNID); err != nil {
			return err
		}
	}
	raw, err := s.box.Open(sub.Secret, subOwner(id))
	if err != nil {
		return err
	}
	var sec subscriptionSecret
	json.Unmarshal(raw, &sec)
	var settings json.RawMessage
	var secret []byte
	var kind *string
	dropFile := false
	switch sub.Kind {
	case "xtream":
		var set xtreamSettings
		json.Unmarshal(sub.Settings, &set)
		if p.Username != nil {
			set.Username = *p.Username
		}
		if p.Password != nil && *p.Password != "" {
			sec.Password = *p.Password
		}
		if p.Server != nil {
			typed := strings.TrimSpace(*p.Server)
			// A full link saved by an earlier version comes back masked: its
			// real secrets are put back only to find the address in it.
			set.Server = keepURLSecrets(typed, set.Server)
			if server, user, pass, ok := xtreamLink(typed); ok {
				set.Server, set.Username, sec.Password = server, user, pass // a full link typed now wins, as on add
			} else if server, _, _, ok := xtreamLink(set.Server); ok {
				// Its credentials were never used (xtream.New drops the
				// query): the fields and the stored password stay.
				set.Server = server
			}
			if err := noCredentialsIn(set.Server); err != nil {
				return err
			}
		}
		if _, err := xtream.New(set.Server, set.Username, sec.Password, nil); err != nil {
			return invalid("%v", err)
		}
		settings, _ = json.Marshal(set)
	case "m3u":
		if p.URL != nil && *p.URL != "" {
			u, err := url.Parse(strings.TrimSpace(*p.URL))
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return invalid("URL della playlist non valido (atteso http:// o https://)")
			}
			if err := noMaskIn(u); err != nil {
				return err
			}
			if _, _, err := cloudLink(u.String()); err != nil {
				return err
			}
			sec.URL = u.String()
			settings, _ = json.Marshal(m3uSettings{Host: u.Hostname()})
			dropFile = true // an address takes the place of a file
		}
		// Saving converts an Xtream Codes link, new or stored, as adding does;
		// a stored one only when it never synced or its panel refused the
		// playlist, since the item ids and category choices change with the
		// kind: a VPN down or a 503 passes and must not convert it.
		typed := p.URL != nil && *p.URL != ""
		if server, user, pass, ok := xtreamLink(sec.URL); ok {
			convert := typed || strings.HasPrefix(sub.SyncError, m3uRefused)
			if !convert && sub.SyncedAt == nil {
				// A restored backup brings back the category choices before
				// the first sync: then there is something to lose.
				chosen, err := s.st.HasCategoryOverrides(ctx, id)
				if err != nil {
					return err
				}
				convert = !chosen
			}
			if convert {
				kind = new(string)
				*kind = "xtream"
				settings, _ = json.Marshal(xtreamSettings{Server: server, Username: user})
				sec = subscriptionSecret{Password: pass}
			}
		}
	case "stalker":
		var set xtreamSettings
		json.Unmarshal(sub.Settings, &set)
		if p.Server != nil {
			set.Server = strings.TrimSpace(*p.Server)
		}
		if p.MAC != nil && *p.MAC != "" {
			mac, err := stalker.NormalizeMAC(*p.MAC)
			if err != nil {
				return invalid("%v", err)
			}
			sec.MAC = mac
		}
		if p.Server != nil {
			if err := noCredentialsIn(set.Server); err != nil {
				return err
			}
		}
		if _, err := stalker.New(set.Server, sec.MAC, nil); err != nil {
			return invalid("%v", err)
		}
		settings, _ = json.Marshal(set)
		s.stalkerTokens.Delete(id)
	}
	rawSecret, _ := json.Marshal(sec)
	secret = s.box.Seal(rawSecret, subOwner(id))
	if err := s.st.UpdateSubscription(ctx, id, p.Name, kind, p.VPNID, settings, secret); err != nil {
		return err
	}
	s.forgetZone(id) // the server may be another one now
	if !dropFile {
		return nil
	}
	return s.st.SetPlaylistFile(ctx, id, nil)
}

// UpdateVPN renames a connection and/or replaces its configuration; a
// running tunnel is closed so the new configuration is used next time.
func (s *Service) UpdateVPN(ctx context.Context, id int64, name, conf *string) error {
	if name != nil {
		n := strings.TrimSpace(*name)
		if n == "" || utf8.RuneCountInString(n) > 80 {
			return invalid("nome della VPN obbligatorio (max 80 caratteri)")
		}
		name = &n
	}
	var sealed []byte
	if conf != nil && strings.TrimSpace(*conf) != "" {
		if v, err := s.st.VPN(ctx, id); err != nil {
			return err
		} else if v.Kind == "system" {
			return invalid("una VPN esterna non ha una configurazione da caricare")
		}
		if _, err := vpn.ParseConfig(strings.NewReader(*conf)); err != nil {
			return invalid("configurazione WireGuard non valida: %v", err)
		}
		sealed = s.box.Seal([]byte(*conf), vpnOwner(id))
	}
	if err := s.st.UpdateVPN(ctx, id, name, sealed); err != nil {
		return err
	}
	if sealed != nil {
		s.closeTunnel(id) // the watchdog reconnects with the new configuration
	}
	return nil
}

// SubscriptionView adds catalog counts and the state of the sync.
type SubscriptionView struct {
	store.Subscription
	Counts      map[string]int `json:"counts"`
	Syncing     bool           `json:"syncing"`
	SyncPhase   string         `json:"sync_phase,omitempty"`
	SyncCount   int            `json:"sync_count,omitempty"`   // entries of the phase read so far
	SyncTotal   int            `json:"sync_total,omitempty"`   // what SyncCount goes to, when known
	SyncStarted int64          `json:"sync_started,omitempty"` // Unix seconds
	SyncSeconds int64          `json:"sync_seconds,omitempty"` // since it started, by the server's clock
	// A sync left running by a process that ended (Android stopped the
	// app's server, a restart): the catalog is the one before it.
	SyncInterrupted bool `json:"sync_interrupted,omitempty"`
	// The last sync this process finished, for the page that waited on it.
	LastSync *SyncResult `json:"last_sync,omitempty"`
}

func (s *Service) Subscriptions(ctx context.Context) ([]SubscriptionView, error) {
	subs, err := s.st.Subscriptions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SubscriptionView, 0, len(subs))
	for _, sub := range subs {
		v, err := s.subscriptionView(ctx, sub)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) subscriptionView(ctx context.Context, sub store.Subscription) (SubscriptionView, error) {
	sub.Settings = withoutCredentials(sub.Settings)
	sub.SyncError = TranslateText(LangOf(ctx), sub.SyncError) // saved in Italian
	v := SubscriptionView{Subscription: sub}
	s.mu.Lock()
	if st := s.syncs[sub.ID]; st != nil {
		v.Syncing = st.running
		if st.running {
			v.SyncPhase, v.SyncCount, v.SyncTotal = T(ctx, st.phase), st.count, st.total
			v.SyncStarted, v.SyncSeconds = st.started.Unix(), int64(time.Since(st.started)/time.Second)
		} else if st.err != nil {
			v.LastSync = &SyncResult{Error: Localize(LangOf(ctx), st.err)}
		} else if st.result != nil {
			r := *st.result
			if st.guideErr != nil {
				r.GuideError = Localize(LangOf(ctx), st.guideErr)
			}
			v.LastSync = &r
		}
	}
	s.mu.Unlock()
	// Counted after the phase is read: a phase past the selection ("Guida
	// TV", the end) never comes with the counts from before it.
	counts, err := s.st.Counts(ctx, sub.ID)
	if err != nil {
		return SubscriptionView{}, err
	}
	v.Counts = counts
	if !v.Syncing {
		var run syncRun
		s.st.Setting(ctx, syncRunKey(sub.ID), &run)
		v.SyncInterrupted = run.Attempts > 0
	}
	return v, nil
}

func (s *Service) DeleteSubscription(ctx context.Context, id int64) error {
	// A running sync would save its catalog under the id, which a new
	// subscription may get.
	if s.syncRunning(id) {
		return ErrBusy
	}
	if err := s.st.DeleteSubscription(ctx, id); err != nil {
		return err
	}
	s.forgetZone(id)
	s.stalkerTokens.Delete(id)
	s.stopActiveOf(id)
	s.mu.Lock()
	if st := s.syncs[id]; st != nil && !st.running {
		delete(s.syncs, id) // nor its last result
	}
	s.mu.Unlock()
	s.st.DeleteSetting(ctx, syncRunKey(id))
	s.st.DeleteSetting(ctx, guideRunKey(id))
	// Variants of removed items may have been primary for other
	// subscriptions' groups.
	_, err := s.ApplySelection(ctx)
	return err
}

// ProviderError is a failure of the provider or of its VPN (refused
// credentials, an answer that cannot be read, a host that does not
// answer): not a fault of VodMax (HTTP 502, not 500).
type ProviderError struct{ Err error }

func (e *ProviderError) Error() string { return e.Err.Error() }
func (e *ProviderError) Unwrap() error { return e.Err }

// ErrBusy means a synchronisation of the same subscription is running.
var ErrBusy = errors.New("sincronizzazione già in corso")

// SyncResult reports a completed synchronisation.
type SyncResult struct {
	store.ImportResult
	Skipped    int           `json:"skipped"`
	Selection  catalog.Stats `json:"selection"`
	Guide      *GuideResult  `json:"guide,omitempty"`
	GuideError string        `json:"guide_error,omitempty"`
	Duration   time.Duration `json:"duration_ms"`
	Error      string        `json:"error,omitempty"` // a failed sync, in the subscription view
}

// syncState is a subscription's sync as this process sees it: the phase
// while it runs (an Italian text, translated when shown), then the outcome.
type syncState struct {
	running  bool
	phase    string
	count    int
	total    int // of count, 0 when unknown
	started  time.Time
	result   *SyncResult
	err      error
	guideErr error // of a sync that ended, shown in the viewer's language
}

// syncRun marks a sync in the database while it runs: a mark left when
// nothing runs means the process ended in the middle of it.
type syncRun struct {
	Started  time.Time `json:"started"`
	Attempts int       `json:"attempts"` // runs in a row that did not finish
}

func syncRunKey(subID int64) string  { return fmt.Sprintf("sync_running:%d", subID) }
func guideRunKey(subID int64) string { return fmt.Sprintf("guide_running:%d", subID) }

// markRun notes in the database that the work of key (a syncRunKey or a
// guideRunKey) starts, counting the runs that did not finish.
func (s *Service) markRun(ctx context.Context, key string) {
	var run syncRun
	s.st.Setting(ctx, key, &run)
	s.st.SetSetting(ctx, key, syncRun{Started: time.Now(), Attempts: run.Attempts + 1})
}

// unmarkRun notes that it finished; work cut by the end of the process
// stays marked, as when Android kills it.
func (s *Service) unmarkRun(ctx context.Context, key string) {
	if s.life.Err() == nil {
		s.st.DeleteSetting(context.WithoutCancel(ctx), key)
	}
}

// beginSync marks a sync of id as running; false if one already runs.
func (s *Service) beginSync(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.syncs[id]; st != nil && st.running {
		return false
	}
	s.syncs[id] = &syncState{running: true, phase: "Mi collego al provider", started: time.Now()}
	return true
}

// syncPhase tells what a running sync is doing; count is the entries read.
func (s *Service) syncPhase(id int64, phase string, count int) {
	s.syncProgress(id, phase, count, 0)
}

// syncProgress is syncPhase with the total that count goes to.
func (s *Service) syncProgress(id int64, phase string, count, total int) {
	s.mu.Lock()
	if st := s.syncs[id]; st != nil {
		st.phase, st.count, st.total = phase, count, total
	}
	s.mu.Unlock()
}

func (s *Service) syncRunning(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.syncs[id]
	return st != nil && st.running
}

// Sync reads the full catalog of a subscription through its VPN and
// replaces the stored one. allowDrop accepts a catalog that shrank by more
// than half.
func (s *Service) Sync(ctx context.Context, id int64, allowDrop bool) (SyncResult, error) {
	if !s.beginSync(id) {
		return SyncResult{}, ErrBusy
	}
	return s.runSync(ctx, id, allowDrop)
}

// StartSync runs Sync in the background and returns the subscription as
// listed, with the phase of its sync, which may be one already running.
func (s *Service) StartSync(ctx context.Context, id int64, allowDrop bool) (SubscriptionView, error) {
	sub, err := s.st.Subscription(ctx, id)
	if err != nil {
		return SubscriptionView{}, err
	}
	if s.beginSync(id) {
		if sub.Kind == "local" {
			s.syncPhase(id, "Leggo la cartella", 0) // not "Mi collego al provider"
		} else if fromFile(sub) {
			s.syncPhase(id, "Leggo il file della playlist", 0)
		}
		// The sync outlives the request: the catalog must not be left
		// half-fetched because a page closed.
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)
		go func() {
			defer cancel()
			defer context.AfterFunc(s.life, cancel)() // but not the process
			s.runSync(bg, id, allowDrop)
		}()
	}
	return s.subscriptionView(ctx, sub)
}

func (s *Service) runSync(ctx context.Context, id int64, allowDrop bool) (res SyncResult, err error) {
	s.markRun(ctx, syncRunKey(id))
	var guideErr error
	defer func() {
		s.unmarkRun(ctx, syncRunKey(id))
		s.mu.Lock()
		st := s.syncs[id]
		st.running, st.err, st.result, st.guideErr = false, err, nil, guideErr
		if err == nil {
			st.result = &res
		}
		s.mu.Unlock()
	}()
	// Failures are saved with s.life: past the sync's own timeout, but not
	// when the process stops (the sync stays marked as interrupted).

	started := time.Now()
	if sub, err := s.st.Subscription(ctx, id); err == nil && sub.Kind == "local" {
		s.syncPhase(id, "Leggo la cartella", 0)
		res, err := s.syncLocal(ctx, sub, allowDrop)
		if err != nil {
			s.st.SetSyncResult(s.life, id, "error", err.Error(), nil)
			return SyncResult{}, err
		}
		// Hidden titles and watch progress from a restored backup.
		if err := s.st.ApplyPendingRestore(ctx); err != nil {
			return SyncResult{}, err
		}
		// Done only once the selection shows the new rows, as below.
		if res.Selection, err = s.applySelection(ctx, id); err != nil {
			s.st.SetSyncResult(s.life, id, "error", err.Error(), nil)
			return SyncResult{}, err
		}
		if err := s.st.SetSyncResult(ctx, id, "ok", "", nil); err != nil {
			return SyncResult{}, err
		}
		res.Duration = time.Since(started) / time.Millisecond
		return res, nil
	}
	snap, err := s.fetch(ctx, id)
	if err != nil {
		var account json.RawMessage
		if snap != nil {
			account = snap.Account
		}
		s.st.SetSyncResult(s.life, id, "error", err.Error(), account)
		var bad ErrInvalid
		if errors.As(err, &bad) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return SyncResult{}, err
		}
		return SyncResult{}, &ProviderError{Err: err}
	}
	s.syncPhase(id, "Salvo il catalogo", 0)
	imported, err := s.st.ReplaceCatalog(ctx, id, snap.Kinds, snap.Categories, snap.Items, allowDrop, func(done, total int) {
		if done < total {
			s.syncProgress(id, "Salvo il catalogo", done, total)
		} else {
			s.syncPhase(id, "Aggiorno l'indice di ricerca", 0)
		}
	})
	if err != nil {
		s.st.SetSyncResult(s.life, id, "error", err.Error(), snap.Account)
		return SyncResult{}, err
	}
	// Hidden titles and watch progress from a restored backup.
	if err := s.st.ApplyPendingRestore(ctx); err != nil {
		return SyncResult{}, err
	}
	// The selection is the step that needs the most memory: the fetched
	// catalog is not kept through it.
	skipped, account := snap.Skipped, snap.Account
	snap = nil
	// New rows stay hidden until the selection shows them, so the sync is
	// done, and its mark goes, only after it: a process stopped during the
	// selection leaves the sync interrupted and the old synced_at, and
	// maintenance does it again.
	s.syncPhase(id, "Applico la selezione", 0)
	stats, err := s.applySelection(ctx, id)
	if err != nil {
		// Saved so that maintenance waits syncRetry instead of starting
		// it again at every tick.
		s.st.SetSyncResult(s.life, id, "error", err.Error(), account)
		return SyncResult{}, err
	}
	if err := s.st.SetSyncResult(ctx, id, "ok", "", account); err != nil {
		return SyncResult{}, err
	}
	s.unmarkRun(ctx, syncRunKey(id)) // the catalog is shown; the guide has its own mark
	result := SyncResult{ImportResult: imported, Skipped: skipped, Selection: stats}
	// The catalog is in and shown from here on; the guide follows, and its
	// failure does not invalidate the catalog.
	if sub, err := s.st.Subscription(ctx, id); err == nil && sub.Kind == "xtream" {
		s.syncPhase(id, "Guida TV", 0)
		g, err := s.SyncGuide(ctx, id)
		s.guideDone(ctx, id, err)
		if err != nil {
			guideErr = err
			result.GuideError = Localize(LangOf(ctx), err)
		} else {
			result.Guide = &g
			s.syncExternalGuides(ctx)
		}
	}
	result.Duration = time.Since(started) / time.Millisecond
	return result, nil
}

func (s *Service) fetch(ctx context.Context, id int64) (*catalog.Snapshot, error) {
	sub, err := s.st.Subscription(ctx, id)
	if err != nil {
		return nil, err
	}
	raw, err := s.box.Open(sub.Secret, subOwner(id))
	if err != nil {
		return nil, err
	}
	var sec subscriptionSecret
	if err := json.Unmarshal(raw, &sec); err != nil {
		return nil, err
	}
	if sub.Kind == "m3u" && sec.URL == "" {
		return s.playlistFromFile(ctx, id) // not even the VPN is needed
	}
	tun, err := s.tunnel(ctx, sub.VPNID)
	if err != nil {
		return nil, fmt.Errorf("VPN: %w", err)
	}
	httpClient := provider.NewHTTPClient(tun, 10*time.Minute)

	switch sub.Kind {
	case "xtream":
		var set xtreamSettings
		if err := json.Unmarshal(sub.Settings, &set); err != nil {
			return nil, err
		}
		client, err := xtream.New(set.Server, set.Username, sec.Password, httpClient)
		if err != nil {
			return nil, err
		}
		client.Progress = func(action string, n int) {
			switch action {
			case "get_live_streams":
				s.syncPhase(id, "Scarico i canali", n)
			case "get_vod_streams":
				s.syncPhase(id, "Scarico i film", n)
			case "get_series":
				s.syncPhase(id, "Scarico le serie", n)
			}
		}
		return catalog.FromXtream(ctx, client)
	case "m3u":
		s.syncPhase(id, "Scarico la playlist", 0)
		// A share link of a cloud drive goes through the same client, and
		// its redirects through the same connection.
		drive, link, err := cloudLink(sec.URL)
		if err != nil {
			return nil, err
		}
		get := func(link string) (*http.Response, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
			if err != nil {
				return nil, provider.Redact(err)
			}
			req.Header.Set("User-Agent", "VodMax")
			resp, err := httpClient.Do(req)
			if err != nil {
				return nil, fmt.Errorf("playlist: %w", provider.Redact(err))
			}
			return resp, nil
		}
		resp, err := get(link)
		if err != nil {
			return nil, err
		}
		defer func() { resp.Body.Close() }()
		body, confirmed := io.Reader(resp.Body), false
		if drive == "Google Drive" && resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			page, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			body = io.MultiReader(bytes.NewReader(page), resp.Body) // a playlist served as a page
			// A large file: once with the fields of the confirmation page.
			if next := driveConfirm(resp.Request.URL, string(page)); next != "" {
				resp.Body.Close()
				again, err := get(next)
				if err != nil {
					return nil, err
				}
				resp, body, confirmed = again, again.Body, true
			}
		}
		if resp.StatusCode != http.StatusOK {
			if drive != "" {
				return nil, cloudError(drive, confirmed)
			}
			if _, _, _, ok := xtreamLink(sec.URL); ok && resp.StatusCode > 599 {
				// Some panels refuse get.php with a status no web server uses
				// (884) but answer player_api.php; the subscription is converted
				// only when the person saves it (m3uRefused). A 401, 403 or 5xx
				// is not that refusal, and saving keeps the playlist.
				return nil, fmt.Errorf("il provider non dà la playlist M3U (risposta HTTP %d): modifica l'abbonamento e salvalo, VodMax userà Xtream Codes con i dati del link", resp.StatusCode)
			}
			return nil, fmt.Errorf("playlist: risposta HTTP %d", resp.StatusCode)
		}
		// The content tells, not the status: Dropbox answers 200 with a
		// page for a link that does not exist.
		p, err := m3u.Parse(io.LimitReader(body, 1<<30), m3u.DefaultLimits)
		if errors.Is(err, m3u.ErrNotPlaylist) && drive != "" {
			return nil, cloudError(drive, confirmed)
		}
		if err != nil {
			return nil, err
		}
		return s.m3uSnapshot(id, p)
	case "stalker":
		client, err := s.stalkerClient(ctx, sub, sec, httpClient)
		if err != nil {
			return nil, err
		}
		s.syncPhase(id, "Scarico il catalogo", 0)
		snap, err := catalog.FromStalker(ctx, client, s.box.Seal, id)
		s.stalkerTokens.Store(id, client.Token())
		return snap, err
	}
	return nil, fmt.Errorf("tipo di abbonamento sconosciuto %q", sub.Kind)
}

// MyList is the viewer's list of films and series.
func (s *Service) MyList(ctx context.Context) ([]store.CatalogItem, error) {
	v := viewerOf(ctx)
	list, err := s.st.MyList(ctx, v.ProfileID, v.audience())
	s.catalogImages(ctx, list)
	return list, err
}

// InMyList tells whether a film or series is in the viewer's list.
func (s *Service) InMyList(ctx context.Context, itemID int64) (bool, error) {
	return s.st.InMyList(ctx, viewerOf(ctx).ProfileID, itemID)
}

// SetMyList adds a film or series to the viewer's list, or removes it.
func (s *Service) SetMyList(ctx context.Context, itemID int64, on bool) error {
	it, err := s.st.PlaybackItem(ctx, itemID)
	if err != nil {
		return err
	}
	if it.Kind != "movie" && it.Kind != "series" {
		return invalid("solo film e serie vanno nella lista")
	}
	if err := s.allowItem(ctx, itemID); err != nil {
		return err
	}
	return s.st.SetFavorite(ctx, viewerOf(ctx).ProfileID, itemID, on)
}

// Catalog and Categories pass through to the store.
func (s *Service) Catalog(ctx context.Context, q store.Query) (store.Page, error) {
	if a := viewerOf(ctx).audience(); a != (store.Audience{}) {
		q.For, q.All = a, false
	}
	page, err := s.st.Catalog(ctx, q)
	s.catalogImages(ctx, page.Items)
	return page, err
}

// catalogImages replaces provider image URLs with signed local ones.
// A film or series without an image of its own can still have the TMDB
// poster, when a key is configured.
func (s *Service) catalogImages(ctx context.Context, items []store.CatalogItem) {
	tmdb := false
	for _, it := range items {
		if it.Image == "" && it.TMDBID != "" {
			tmdb = s.tmdbClient(ctx) != nil
			break
		}
	}
	limited := viewerOf(ctx).LocalOnly
	for i := range items {
		// The stored count includes the provider's versions.
		if limited && items[i].VariantCount > 1 {
			if list, err := s.versions(ctx, items[i].ID); err == nil {
				items[i].VariantCount = len(list)
			}
		}
		if items[i].Image != "" || (tmdb && items[i].TMDBID != "" && items[i].Kind != "live") {
			items[i].Logo = s.LogoURL(items[i].ID)
		}
		items[i].Image = ""
	}
}

// BrowseCategories lists the categories with titles the viewer can see,
// by name or in the provider's order.
func (s *Service) BrowseCategories(ctx context.Context, kind string, providerOrder bool) ([]store.BrowseCategory, error) {
	if kind != "movie" && kind != "series" && kind != "live" {
		return nil, invalid("tipo non valido")
	}
	return s.st.BrowseCategories(ctx, kind, viewerOf(ctx).audience(), providerOrder)
}

// m3uRefused starts the error of fetch for a playlist link whose panel
// refuses get.php. Sync errors are saved untranslated, so a saved one that
// starts with it tells UpdateSubscription to convert the link.
const m3uRefused = "il provider non dà la playlist M3U ("

// xtreamLink reads an Xtream Codes playlist link
// (http://host:port/get.php?username=…&password=…) or API link
// (…/player_api.php?…): the same panel answers player_api.php with those
// credentials, and gives films, series, the guide and the account state
// that a plain M3U lacks.
func xtreamLink(raw string) (server, username, password string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", "", false
	}
	prefix, found := strings.CutSuffix(u.Path, "/get.php")
	if !found {
		prefix, found = strings.CutSuffix(u.Path, "/player_api.php")
	}
	q := u.Query()
	username, password = q.Get("username"), q.Get("password")
	// *** is a saved link shown masked (hideURLSecrets), not a credential.
	if !found || username == "" || password == "" || username == "***" || password == "***" {
		return "", "", "", false
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: prefix}).String(), username, password, true
}

// noCredentialsIn refuses a server address with a user name or password in
// it: they have their own sealed fields, while the address is shown.
func noCredentialsIn(server string) error {
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil {
		return nil
	}
	hidden := u.User != nil
	for k := range u.Query() {
		hidden = hidden || secretParam.MatchString(k)
	}
	if hidden {
		return invalid("l'indirizzo del server non deve contenere nome utente e password: usa i campi appositi")
	}
	return nil
}

// noMaskIn refuses a playlist address copied in its hidden form
// (hideURLSecrets): its *** would go to the provider as the credentials.
func noMaskIn(u *url.URL) error {
	pw, _ := u.User.Password()
	masked := pw == "***"
	for k, v := range u.Query() {
		masked = masked || secretParam.MatchString(k) && slices.Contains(v, "***")
	}
	if masked {
		return invalid("il link contiene *** al posto dei dati di accesso: incolla il link completo del provider")
	}
	return nil
}

// withoutCredentials hides a user name and password that an address saved
// by an earlier version may carry.
func withoutCredentials(settings json.RawMessage) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(settings, &m) != nil {
		return settings
	}
	server, _ := m["server"].(string)
	u, err := url.Parse(server)
	if server == "" || err != nil {
		return settings
	}
	u.User = nil
	shown := hideURLSecrets(u.String())
	if shown == server {
		return settings
	}
	m["server"] = shown
	out, err := json.Marshal(m)
	if err != nil {
		return settings
	}
	return out
}
