package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestSystemCSSFetchesLiveAndFallsBack(t *testing.T) {
	h := hub.New(&hub.MockSource{}, hub.Options{})
	s := New(h, "127.0.0.1:2942", "127.0.0.1:2943", nil)

	liveCSS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(":root { --surface: #111111; }\n.tv-panel { color: red; }\n"))
	}))
	defer liveCSS.Close()
	s.SetDesignCSSURL(liveCSS.URL)

	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	res, err := http.Get(ts.URL + "/system.css")
	if err != nil {
		t.Fatalf("get live system.css: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", res.StatusCode)
	}
	buf := make([]byte, 256)
	n, _ := res.Body.Read(buf)
	if !strings.Contains(string(buf[:n]), "--surface: #111111;") {
		t.Fatalf("expected live CSS from website, got %q", string(buf[:n]))
	}

	// Unreachable URL falls back cleanly to embedded CSS
	s.SetDesignCSSURL("http://127.0.0.1:1/unreachable.css")
	res2, err := http.Get(ts.URL + "/system.css")
	if err != nil {
		t.Fatalf("get fallback system.css: %v", err)
	}
	defer res2.Body.Close()
	buf2 := make([]byte, 512)
	n2, _ := res2.Body.Read(buf2)
	if !strings.Contains(string(buf2[:n2]), "--surface: #0d1424;") {
		t.Fatalf("expected embedded fallback CSS, got %q", string(buf2[:n2]))
	}
}

func TestDetailPageAndLocalOnlyRawStream(t *testing.T) {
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

	// /detail HTML page renders
	res, err := http.Get(ts.URL + "/detail")
	if err != nil {
		t.Fatalf("get /detail: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /detail, got %d", res.StatusCode)
	}

	// /detail/raw rejects non-local origins
	remoteReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/detail/raw", nil)
	remoteReq.Header.Set("Origin", "https://tonightintheverse.com")
	remoteRes, err := http.DefaultClient.Do(remoteReq)
	if err != nil {
		t.Fatalf("remote /detail/raw: %v", err)
	}
	_ = remoteRes.Body.Close()
	if remoteRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for remote /detail/raw, got %d", remoteRes.StatusCode)
	}

	// /detail/ws rejects non-local origins and streams raw frames locally
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/detail/ws"
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"https://tonightintheverse.com"}}); err == nil {
		t.Fatalf("expected remote /detail/ws dial to fail")
	} else if resp != nil && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for remote /detail/ws, got %d", resp.StatusCode)
	}

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"http://127.0.0.1:2943"}})
	if err != nil {
		t.Fatalf("dial local /detail/ws: %v", err)
	}
	defer conn.Close()

	deadline := time.Now().Add(2 * time.Second)
	var raw hub.RawSnapshot
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read /detail/ws: %v", err)
		}
		if err := json.Unmarshal(msg, &raw); err != nil {
			t.Fatalf("unmarshal raw snapshot: %v", err)
		}
		if raw.GameConnected && len(raw.Frame) > 0 {
			break
		}
	}
	if !raw.GameConnected || len(raw.Frame) == 0 {
		t.Fatalf("did not receive live raw frame over /detail/ws: %+v", raw)
	}
}

func TestTelemetryConfigEndpoints(t *testing.T) {
	h := hub.New(&hub.MockSource{Interval: 40 * time.Millisecond}, hub.Options{
		HelperVersion: "0.1.0-test",
		Throttle:      10 * time.Millisecond,
	})
	s := New(h, "127.0.0.1:2942", "127.0.0.1:2943", nil)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	// Reject non-local origin
	remoteReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/telemetry-config", nil)
	remoteReq.Header.Set("Origin", "https://tonightintheverse.com")
	remoteRes, err := http.DefaultClient.Do(remoteReq)
	if err != nil {
		t.Fatalf("remote /telemetry-config: %v", err)
	}
	_ = remoteRes.Body.Close()
	if remoteRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for remote /telemetry-config, got %d", remoteRes.StatusCode)
	}

	// Set and unset user.cfg via POST /telemetry-config/cfg
	dir := t.TempDir()
	liveDir := filepath.Join(dir, "LIVE")
	if err := os.MkdirAll(liveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(liveDir, "user.cfg")

	setBody := strings.NewReader(`{"path":` + `"` + filepath.ToSlash(cfgPath) + `"` + `,"enabled":true}`)
	setRes, err := http.Post(ts.URL+"/telemetry-config/cfg", "application/json", setBody)
	if err != nil {
		t.Fatalf("post /telemetry-config/cfg enable: %v", err)
	}
	defer setRes.Body.Close()
	if setRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on enable, got %d", setRes.StatusCode)
	}
	var status struct {
		Configs []struct {
			ConfigPath string `json:"configPath"`
			Exists     bool   `json:"exists"`
			Enabled    bool   `json:"enabled"`
		} `json:"configs"`
	}
	if err := json.NewDecoder(setRes.Body).Decode(&status); err != nil {
		t.Fatalf("decode enable response: %v", err)
	}
	var foundEnabled bool
	for _, c := range status.Configs {
		if filepath.Clean(c.ConfigPath) == filepath.Clean(cfgPath) && c.Exists && c.Enabled {
			foundEnabled = true
		}
	}
	if !foundEnabled {
		t.Fatalf("expected %s to be enabled in response: %+v", cfgPath, status.Configs)
	}

	unsetBody := strings.NewReader(`{"path":` + `"` + filepath.ToSlash(cfgPath) + `"` + `,"enabled":false}`)
	unsetRes, err := http.Post(ts.URL+"/telemetry-config/cfg", "application/json", unsetBody)
	if err != nil {
		t.Fatalf("post /telemetry-config/cfg disable: %v", err)
	}
	defer unsetRes.Body.Close()
	if unsetRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on disable, got %d", unsetRes.StatusCode)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read user.cfg after unset: %v", err)
	}
	if strings.Contains(string(data), "server.game.telemetry.enabled") {
		t.Fatalf("expected telemetry key removed after unset, got %q", string(data))
	}
}

func TestPassphraseConfigEndpoints(t *testing.T) {
	h := hub.New(&hub.MockSource{Interval: 40 * time.Millisecond}, hub.Options{
		HelperVersion: "0.1.0-test",
		Throttle:      10 * time.Millisecond,
	})
	s := New(h, "127.0.0.1:2942", "127.0.0.1:2943", nil)
	s.SetFlagPassphrase("alpha-bravo-charlie")
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	// Reject non-local origin
	remoteReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/telemetry-config/passphrase", nil)
	remoteReq.Header.Set("Origin", "https://tonightintheverse.com")
	remoteRes, err := http.DefaultClient.Do(remoteReq)
	if err != nil {
		t.Fatalf("remote passphrase GET: %v", err)
	}
	_ = remoteRes.Body.Close()
	if remoteRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for remote passphrase GET, got %d", remoteRes.StatusCode)
	}

	// Local GET returns status without leaking secret
	res, err := http.Get(ts.URL + "/telemetry-config/passphrase")
	if err != nil {
		t.Fatalf("local passphrase GET: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", res.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatalf("decode passphrase GET: %v", err)
	}
	if payload["configured"] != true || payload["source"] != "flag" {
		t.Fatalf("unexpected passphrase payload: %+v", payload)
	}
	if raw, _ := json.Marshal(payload); strings.Contains(string(raw), "alpha-bravo-charlie") {
		t.Fatalf("passphrase leaked in HTTP JSON: %s", raw)
	}

	// Invalid non-ASCII passphrase returns 400
	badRes, err := http.Post(ts.URL+"/telemetry-config/passphrase", "application/json", strings.NewReader(`{"passphrase":"bad-é"}`))
	if err != nil {
		t.Fatalf("post invalid passphrase: %v", err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid passphrase, got %d", badRes.StatusCode)
	}

	// Retry wakes cleanly
	retryRes, err := http.Post(ts.URL+"/telemetry-config/passphrase", "application/json", strings.NewReader(`{"retry":true}`))
	if err != nil {
		t.Fatalf("post retry: %v", err)
	}
	_ = retryRes.Body.Close()
	if retryRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on retry, got %d", retryRes.StatusCode)
	}
}

func TestLogHistoryCORSAndEndpoint(t *testing.T) {
	tmp := t.TempDir()
	chDir := filepath.Join(tmp, "LIVE")
	if err := os.MkdirAll(chDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logText := strings.Join([]string{
		"<2026-12-10T16:48:00.000Z> Log started",
		"<2026-12-10T16:48:01.000Z> [Trace] Environment:   PUB",
		"<2026-12-10T16:55:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification \"Contract Complete: Routine Patrol: \" [1] to queue. New queue size: 1, MissionId: [aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa], ObjectiveId: []",
		"<2026-12-10T16:55:01.000Z> [Notice] <MissionEnded> Received MissionEnded push message for: mission_id aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa - mission_state MISSION_STATE_COMPLETED",
	}, "\n")
	if err := os.WriteFile(filepath.Join(chDir, "Game.log"), []byte(logText), 0o644); err != nil {
		t.Fatal(err)
	}

	h := hub.New(&hub.MockSource{}, hub.Options{})
	s := New(h, "127.0.0.1:2942", "127.0.0.1:2943", nil)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	// Preflight from allowed hosted origin
	preReq, _ := http.NewRequest(http.MethodOptions, ts.URL+"/log-history", nil)
	preReq.Header.Set("Origin", "https://tonightintheverse.srjwebster.com")
	preReq.Header.Set("Access-Control-Request-Private-Network", "true")
	preRes, err := http.DefaultClient.Do(preReq)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	_ = preRes.Body.Close()
	if preRes.StatusCode != http.StatusNoContent || preRes.Header.Get("Access-Control-Allow-Origin") != "https://tonightintheverse.srjwebster.com" {
		t.Fatalf("unexpected preflight response: status=%d cors=%q", preRes.StatusCode, preRes.Header.Get("Access-Control-Allow-Origin"))
	}

	// Disallowed origin rejected
	badReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/log-history", nil)
	badReq.Header.Set("Origin", "https://evil.example.net")
	badRes, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("bad origin GET: %v", err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed origin, got %d", badRes.StatusCode)
	}

	// Allowed GET with custom path
	okReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/log-history?path="+tmp, nil)
	okReq.Header.Set("Origin", "https://tonightintheverse.srjwebster.com")
	okRes, err := http.DefaultClient.Do(okReq)
	if err != nil {
		t.Fatalf("allowed GET: %v", err)
	}
	defer okRes.Body.Close()
	if okRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", okRes.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(okRes.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if int(payload["pubLogs"].(float64)) < 1 {
		t.Fatalf("expected pubLogs >= 1, got %v", payload["pubLogs"])
	}
}
