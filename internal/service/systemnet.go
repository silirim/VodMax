package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/silirim/vodmax/internal/vpn"
)

// systemNetwork is the "VPN" of kind system: the user runs a VPN outside
// VodMax (on the device, or on the router for the whole network), so the
// provider is reached through the normal network. VodMax cannot verify
// that this traffic really goes through a VPN.
type systemNetwork struct{}

func (systemNetwork) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return d.DialContext(ctx, network, address)
}

func (systemNetwork) Up() bool { return true }

// Status reports it as connected: there is no tunnel to watch.
func (systemNetwork) Status() vpn.Status { return vpn.Status{Connected: true} }

func (systemNetwork) Close() {}

// imageNetwork is the normal network for images. Their addresses come
// from playlists, so they must not reach this machine's own services
// (loopback) or link-local ones (cloud metadata), not even through a
// redirect. LAN addresses stay allowed: a playlist server in the house
// may host its logos.
type imageNetwork struct{ systemNetwork }

func (imageNetwork) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, Control: refuseLocal}
	return d.DialContext(ctx, network, address)
}

var errLocalAddress = errors.New("indirizzo locale non permesso per le immagini")

// refuseLocal checks the address actually dialled, after name resolution.
func refuseLocal(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return errLocalAddress
	}
	return nil
}

// publicIPURL answers "ip=…" and "loc=…" (the country); by address, so no
// name to resolve. A variable for the tests.
var publicIPURL = "https://1.1.1.1/cdn-cgi/trace"

// VPNPublicIP asks, through a VPN already in use, the address its traffic
// leaves from (what the provider sees) and that address's country.
func (s *Service) VPNPublicIP(ctx context.Context, id int64) (ip, country string, err error) {
	s.mu.Lock()
	t := s.tunnels[id]
	s.mu.Unlock()
	if t == nil || !t.Up() {
		return "", "", invalid("VPN non collegata")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, publicIPURL, nil)
	if err != nil {
		return "", "", err
	}
	client := &http.Client{Transport: &http.Transport{DialContext: t.DialContext, DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("indirizzo pubblico non letto: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", "", err
	}
	for _, line := range strings.Split(string(body), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k == "ip" {
			ip = v
		} else if ok && k == "loc" {
			country = v
		}
	}
	if net.ParseIP(ip) == nil {
		return "", "", errors.New("indirizzo pubblico non letto: risposta inattesa")
	}
	return ip, country, nil
}
