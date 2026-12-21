package service

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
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

// Asking again and again leaves no connection open through the VPN.
func TestVPNPublicIPLeavesNoConnection(t *testing.T) {
	s, _ := oneConnectionService(t)
	var open atomic.Int32
	trace := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ip=203.0.113.7\nloc=CH\n"))
	}))
	trace.Config.ConnState = func(c net.Conn, st http.ConnState) {
		switch st {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed:
			open.Add(-1)
		}
	}
	trace.Start()
	defer trace.Close()
	old := publicIPURL
	publicIPURL = trace.URL
	defer func() { publicIPURL = old }()
	s.mu.Lock()
	s.tunnels[1] = systemNetwork{}
	s.mu.Unlock()
	for range 5 {
		if _, _, err := s.VPNPublicIP(context.Background(), 1); err != nil {
			t.Fatal(err)
		}
	}
	for deadline := time.Now().Add(2 * time.Second); open.Load() > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d connections left open", open.Load())
		}
	}
}
