package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/srjwebster/tonight-telemetry/internal/hub"
	"github.com/srjwebster/tonight-telemetry/internal/updater"
)

const DefaultSiteURL = "https://tonightintheverse.srjwebster.com/"

//go:embed ui.html
var uiHTML string

type Server struct {
	hub          *hub.Hub
	updater      *updater.Updater
	gameAddress  string
	listenAddr   string
	extraOrigins []string
	allowAll     bool
	upgrader     websocket.Upgrader
}

func (s *Server) SetUpdater(u *updater.Updater) {
	s.updater = u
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
	mux.HandleFunc("/update", s.handleUpdateState)
	mux.HandleFunc("/update/check", s.handleUpdateCheck)
	mux.HandleFunc("/update/apply", s.handleUpdateApply)
	mux.HandleFunc("/update/auto", s.handleUpdateAuto)
	return mux
}

func isLocalOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "localhost" || h == "127.0.0.1"
}

func (s *Server) handleUpdateState(w http.ResponseWriter, r *http.Request) {
	if !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.updater == nil {
		http.Error(w, "updater unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s.updater.State())
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.updater == nil {
		http.Error(w, "updater unavailable", http.StatusServiceUnavailable)
		return
	}
	_ = s.updater.Check(r.Context())
	s.handleUpdateState(w, r)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.updater == nil {
		http.Error(w, "updater unavailable", http.StatusServiceUnavailable)
		return
	}
	go func() {
		_ = s.updater.Apply(context.Background())
	}()
	s.handleUpdateState(w, r)
}

func (s *Server) handleUpdateAuto(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.updater == nil {
		http.Error(w, "updater unavailable", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		AutoUpdate bool `json:"autoUpdate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.updater.SetAutoUpdate(body.AutoUpdate)
	s.handleUpdateState(w, r)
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
	siteJSON, _ := json.Marshal(DefaultSiteURL)
	body := strings.NewReplacer(
		"{{GAME_ADDR}}", html.EscapeString(s.gameAddress),
		"{{LISTEN_ADDR}}", html.EscapeString(s.listenAddr),
		"{{SITE_URL_JSON}}", string(siteJSON),
	).Replace(uiHTML)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(body))
}
