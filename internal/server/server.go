package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/srjwebster/tonight-telemetry/internal/hub"
	"github.com/srjwebster/tonight-telemetry/internal/scconfig"
	"github.com/srjwebster/tonight-telemetry/internal/updater"
)

const DefaultSiteURL = "https://tonightintheverse.srjwebster.com/"

//go:embed ui.html
var uiHTML string

//go:embed detail.html
var detailHTML string

//go:embed fallback-system.css
var fallbackSystemCSS string

type Server struct {
	hub            *hub.Hub
	updater        *updater.Updater
	gameAddress    string
	listenAddr     string
	designCSSURL   string
	extraOrigins   []string
	allowAll       bool
	upgrader       websocket.Upgrader
	localUpgrader  websocket.Upgrader
	cssMu          sync.Mutex
	cssBody        string
	cssAt          time.Time
	cfgMu          sync.RWMutex
	flagPassphrase string
	customCfgPath  string
}

func (s *Server) SetDesignCSSURL(u string) {
	s.cssMu.Lock()
	s.designCSSURL = u
	s.cssBody = ""
	s.cssAt = time.Time{}
	s.cssMu.Unlock()
}

func (s *Server) SetUpdater(u *updater.Updater) {
	s.updater = u
}

func (s *Server) SetFlagPassphrase(p string) {
	s.cfgMu.Lock()
	s.flagPassphrase = p
	s.cfgMu.Unlock()
}

// CurrentPassphrase resolves the active Star Citizen telemetry passphrase without caching stale values.
func (s *Server) CurrentPassphrase() string {
	s.cfgMu.RLock()
	flagPass := s.flagPassphrase
	customPath := s.customCfgPath
	s.cfgMu.RUnlock()
	return scconfig.ResolvePassphrase(flagPass, customPath).Passphrase
}

func (s *Server) passphraseStatus(customPath string) map[string]any {
	s.cfgMu.RLock()
	flagPass := s.flagPassphrase
	if strings.TrimSpace(customPath) == "" {
		customPath = s.customCfgPath
	}
	s.cfgMu.RUnlock()
	res := scconfig.ResolvePassphrase(flagPass, customPath)
	return map[string]any{
		"configured": res.Configured,
		"source":     res.Source,
		"channel":    res.Channel,
		"file":       res.File,
		"masked":     scconfig.MaskPassphrase(res.Passphrase),
		"err":        res.Err,
	}
}

func New(h *hub.Hub, gameAddress, listenAddr string, extraOrigins []string) *Server {
	s := &Server{
		hub:          h,
		gameAddress:  gameAddress,
		listenAddr:   listenAddr,
		designCSSURL: strings.TrimRight(DefaultSiteURL, "/") + "/design/system.css",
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
	s.localUpgrader = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 8192,
		CheckOrigin: func(r *http.Request) bool {
			return isLocalOrigin(r.Header.Get("Origin"))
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
	mux.HandleFunc("/detail", s.handleDetail)
	mux.HandleFunc("/detail/raw", s.handleDetailRaw)
	mux.HandleFunc("/detail/ws", s.handleDetailWS)
	mux.HandleFunc("/system.css", s.handleSystemCSS)
	mux.HandleFunc("/status", s.handleStatus)
	mux.HandleFunc("/log-history", s.handleLogHistory)
	mux.HandleFunc("/ws", s.handleWS)
	mux.HandleFunc("/update", s.handleUpdateState)
	mux.HandleFunc("/update/check", s.handleUpdateCheck)
	mux.HandleFunc("/update/apply", s.handleUpdateApply)
	mux.HandleFunc("/update/auto", s.handleUpdateAuto)
	mux.HandleFunc("/telemetry-config", s.handleTelemetryConfig)
	mux.HandleFunc("/telemetry-config/env", s.handleTelemetryConfigEnv)
	mux.HandleFunc("/telemetry-config/cfg", s.handleTelemetryConfigCfg)
	mux.HandleFunc("/telemetry-config/passphrase", s.handleTelemetryConfigPassphrase)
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

func (s *Server) handleTelemetryConfig(w http.ResponseWriter, r *http.Request) {
	if !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	custom := strings.TrimSpace(r.URL.Query().Get("path"))
	if custom != "" {
		s.cfgMu.Lock()
		s.customCfgPath = custom
		s.cfgMu.Unlock()
	} else {
		s.cfgMu.RLock()
		custom = s.customCfgPath
		s.cfgMu.RUnlock()
	}
	st := scconfig.Inspect(custom)
	payload := struct {
		scconfig.Status
		Passphrase map[string]any `json:"passphrase"`
	}{
		Status:     st,
		Passphrase: s.passphraseStatus(custom),
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) handleTelemetryConfigEnv(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var body struct {
		Enabled    bool   `json:"enabled"`
		CustomPath string `json:"customPath"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := scconfig.SetEnvTelemetry(body.Enabled); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(scconfig.Inspect(body.CustomPath))
}

func (s *Server) handleTelemetryConfigCfg(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var body struct {
		Path       string `json:"path"`
		Enabled    bool   `json:"enabled"`
		CustomPath string `json:"customPath"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	target := strings.TrimSpace(body.Path)
	if target == "" {
		http.Error(w, "path is required", http.StatusBadRequest)
		return
	}
	if err := scconfig.UpdateUserCfg(target, body.Enabled); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	custom := strings.TrimSpace(body.CustomPath)
	if custom == "" {
		custom = target
	}
	s.cfgMu.Lock()
	s.customCfgPath = custom
	s.cfgMu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(scconfig.Inspect(custom))
}

func (s *Server) handleTelemetryConfigPassphrase(w http.ResponseWriter, r *http.Request) {
	if !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch r.Method {
	case http.MethodGet:
		custom := strings.TrimSpace(r.URL.Query().Get("path"))
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(s.passphraseStatus(custom))
	case http.MethodPost:
		var body struct {
			Passphrase string `json:"passphrase"`
			Clear      bool   `json:"clear"`
			Retry      bool   `json:"retry"`
			CustomPath string `json:"customPath"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if custom := strings.TrimSpace(body.CustomPath); custom != "" {
			s.cfgMu.Lock()
			s.customCfgPath = custom
			s.cfgMu.Unlock()
		}
		if body.Clear {
			if err := scconfig.SaveManualPassphrase(""); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		} else if !body.Retry {
			if _, err := scconfig.ValidatePassphrase(body.Passphrase); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if err := scconfig.SaveManualPassphrase(body.Passphrase); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		s.hub.NotifyReconnect()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(s.passphraseStatus(body.CustomPath))
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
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

func (s *Server) handleLogHistory(w http.ResponseWriter, r *http.Request) {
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
	custom := strings.TrimSpace(r.URL.Query().Get("path"))
	if custom == "" {
		s.cfgMu.RLock()
		custom = s.customCfgPath
		s.cfgMu.RUnlock()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(scconfig.ScanLogHistory(custom))
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	streamWS(w, r, &s.upgrader, s.hub.Subscribe)
}

func (s *Server) handleDetailWS(w http.ResponseWriter, r *http.Request) {
	streamWS(w, r, &s.localUpgrader, s.hub.SubscribeRaw)
}

func (s *Server) handleDetailRaw(w http.ResponseWriter, r *http.Request) {
	if !isLocalOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s.hub.RawSnapshot())
}

func streamWS[T any](w http.ResponseWriter, r *http.Request, upgrader *websocket.Upgrader, subscribe func() (<-chan T, func())) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ch, unsub := subscribe()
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
		case msg, ok := <-ch:
			if !ok {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(msg); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleSystemCSS(w http.ResponseWriter, r *http.Request) {
	s.cssMu.Lock()
	cached := s.cssBody
	fresh := cached != "" && time.Since(s.cssAt) < 15*time.Minute
	targetURL := s.designCSSURL
	s.cssMu.Unlock()

	if !fresh && targetURL != "" {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
		if err == nil {
			client := &http.Client{Timeout: 3 * time.Second}
			if resp, err := client.Do(req); err == nil {
				func() {
					defer resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						if b, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024)); err == nil {
							txt := string(b)
							if strings.Contains(txt, "--surface:") && strings.Contains(txt, ".tv-panel") {
								cached = txt
								s.cssMu.Lock()
								s.cssBody = txt
								s.cssAt = time.Now()
								s.cssMu.Unlock()
							}
						}
					}
				}()
			}
		}
	}

	if cached == "" {
		cached = fallbackSystemCSS
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(cached))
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

func (s *Server) handleDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body := strings.NewReplacer(
		"{{GAME_ADDR}}", html.EscapeString(s.gameAddress),
		"{{LISTEN_ADDR}}", html.EscapeString(s.listenAddr),
	).Replace(detailHTML)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(body))
}
