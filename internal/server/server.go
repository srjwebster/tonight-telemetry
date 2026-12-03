package server

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/srjwebster/tonight-telemetry/internal/hub"
)

type Server struct {
	hub          *hub.Hub
	gameAddress  string
	listenAddr   string
	extraOrigins []string
	allowAll     bool
	upgrader     websocket.Upgrader
}

func New(h *hub.Hub, gameAddress, listenAddr string, extraOrigins []string) *Server {
	s := &Server{
		hub:         h,
		gameAddress: gameAddress,
		listenAddr:  listenAddr,
	}
	for _, o := range extraOrigins {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		if o == "*" {
			s.allowAll = true
			continue
		}
		s.extraOrigins = append(s.extraOrigins, strings.ToLower(strings.TrimRight(o, "/")))
	}
	s.upgrader = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			return s.OriginAllowed(r.Header.Get("Origin"))
		},
	}
	return s
}

func (s *Server) OriginAllowed(origin string) bool {
	if origin == "" || s.allowAll {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	norm := strings.ToLower(strings.TrimRight(origin, "/"))
	for _, extra := range s.extraOrigins {
		if norm == extra {
			return true
		}
	}
	if host == "localhost" || host == "127.0.0.1" {
		return true
	}
	if u.Scheme == "https" && (host == "tonightintheverse.com" || strings.HasSuffix(host, ".tonightintheverse.com") || host == "tonightintheverse.srjwebster.com") {
		return true
	}
	if strings.HasSuffix(host, ".sslip.io") {
		return true
	}
	return false
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/status", s.handleStatus)
	mux.HandleFunc("/ws", s.handleWS)
	return mux
}

func (s *Server) writeCORS(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if !s.OriginAllowed(origin) {
		return false
	}
	if s.allowAll {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	} else {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
	}
	return true
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if !s.writeCORS(w, r) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s.hub.Snapshot())
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ch, unsub := s.hub.Subscribe()
	defer unsub()

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.SetReadLimit(1024)
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-done:
			return
		case <-ping.C:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case snap, ok := <-ch:
			if !ok {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(snap); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	snap := s.hub.Snapshot()
	statusText := "Waiting for Star Citizen on " + s.gameAddress
	if snap.GameConnected {
		statusText = "Connected to Star Citizen"
	}
	placeText := "Unknown"
	if snap.Location != nil && snap.Location.Place != nil {
		placeText = strings.Join(snap.Location.Hierarchy, " / ")
	}
	shipText := "None"
	if snap.Ship != nil {
		if snap.Ship.ClassName != nil {
			shipText = *snap.Ship.ClassName
		} else if snap.Ship.Name != nil {
			shipText = *snap.Ship.Name
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Tonight in the Verse · Telemetry Helper</title><style>body{font-family:system-ui,-apple-system,sans-serif;max-width:640px;margin:2rem auto;padding:0 1rem;background:#0d1424;color:#e9edf5;line-height:1.5}code{background:#18233a;padding:2px 6px}dl{display:grid;grid-template-columns:11rem 1fr;gap:.5rem 1rem;border-top:1px solid #2a3754;padding-top:1rem}dt{color:#9aa6bd;text-transform:uppercase;font-size:.75rem;letter-spacing:.1em}dd{margin:0}a{color:#e3b562}</style></head><body><h1>Tonight in the Verse · Telemetry Helper</h1><p>Read-only bridge between Star Citizen (` + html.EscapeString(s.gameAddress) + `) and Tonight in the Verse in your browser.</p><dl><dt>Version</dt><dd>` + html.EscapeString(snap.HelperVersion) + `</dd><dt>Game</dt><dd>` + html.EscapeString(statusText) + `</dd><dt>WebSocket</dt><dd><code>ws://` + html.EscapeString(s.listenAddr) + `/ws</code></dd><dt>JSON status</dt><dd><a href="/status"><code>/status</code></a></dd><dt>Location</dt><dd>` + html.EscapeString(placeText) + `</dd><dt>Ship</dt><dd>` + html.EscapeString(shipText) + `</dd></dl><p>To turn telemetry on in Star Citizen 5.0+, add <code>server.game.telemetry.enabled=1</code> to <code>user.cfg</code>. In 4.10.x, set <code>GRPC_CLIENT_SERVER_ENABLED=true</code>.</p></body></html>`))
}
