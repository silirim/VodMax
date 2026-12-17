package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The address the provider sees is read through the VPN in use; a VPN not
// in use is not started for it.
func TestVPNPublicIP(t *testing.T) {
	s, _ := oneConnectionService(t)
	trace := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("fl=1\nip=203.0.113.7\nts=1\nloc=CH\n"))
	}))
	defer trace.Close()
	old := publicIPURL
	publicIPURL = trace.URL
	defer func() { publicIPURL = old }()
	if _, _, err := s.VPNPublicIP(context.Background(), 1); err == nil {
		t.Fatal("VPN not in use: no error")
	}
	s.mu.Lock()
	s.tunnels[1] = systemNetwork{}
	s.mu.Unlock()
	ip, country, err := s.VPNPublicIP(context.Background(), 1)
	if err != nil || ip != "203.0.113.7" || country != "CH" {
		t.Fatalf("got %q %q %v", ip, country, err)
	}
}
