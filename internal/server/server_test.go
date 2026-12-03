package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/srjwebster/tonight-telemetry/internal/hub"
)

func TestOriginAllowlist(t *testing.T) {
	h := hub.New(&hub.MockSource{}, hub.Options{})
	s := New(h, "127.0.0.1:2942", "127.0.0.1:2943", []string{"https://staging.example.com/"})

	allowed := []string{
		"",
		"https://tonightintheverse.com",
		"https://www.tonightintheverse.com",
		"https://tonightintheverse.srjwebster.com",
		"http://localhost:8000",
		"http://127.0.0.1:5173",
		"http://verse-compass.49.12.67.95.sslip.io",
		"https://staging.example.com",
	}
	for _, o := range allowed {
		if !s.OriginAllowed(o) {
			t.Errorf("expected origin %q to be allowed", o)
		}
	}

	denied := []string{
		"http://tonightintheverse.com",
		"http://tonightintheverse.srjwebster.com",
		"https://evil.example.net",
		"not-a-url",
	}
	for _, o := range denied {
		if s.OriginAllowed(o) {
			t.Errorf("expected origin %q to be denied", o)
		}
	}
}

func TestStatusPNAAndWebSocketStreaming(t *testing.T) {
	h := hub.New(&hub.MockSource{Interval: 40 * time.Millisecond}, hub.Options{
		HelperVersion: "0.1.0-test",
		Throttle:      10 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Run(ctx)

	s := New(h, "127.0.0.1:2942", "127.0.0.1:2943", nil)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	// PNA preflight check
	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/status", nil)
	req.Header.Set("Origin", "https://tonightintheverse.com")
	req.Header.Set("Access-Control-Request-Private-Network", "true")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", res.StatusCode)
	}
	if res.Header.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Fatalf("expected PNA header, got %q", res.Header.Get("Access-Control-Allow-Private-Network"))
	}

	// Disallowed origin rejected
	badReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/status", nil)
	badReq.Header.Set("Origin", "https://evil.example.net")
	badRes, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("bad origin request: %v", err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed origin, got %d", badRes.StatusCode)
	}

	// WebSocket receives live snapshot
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	hdr := http.Header{"Origin": []string{"https://tonightintheverse.com"}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()

	deadline := time.Now().Add(2 * time.Second)
	var live hub.Snapshot
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read ws: %v", err)
		}
		if err := json.Unmarshal(msg, &live); err != nil {
			t.Fatalf("unmarshal snapshot: %v", err)
		}
		if live.GameConnected && live.Location != nil {
			break
		}
	}
	if !live.GameConnected || live.Location == nil || live.Ship == nil {
		t.Fatalf("did not receive live mock snapshot over WS: %+v", live)
	}
}
