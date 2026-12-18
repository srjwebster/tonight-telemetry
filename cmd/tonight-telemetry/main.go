package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/srjwebster/tonight-telemetry/internal/hub"
	"github.com/srjwebster/tonight-telemetry/internal/server"
	"github.com/srjwebster/tonight-telemetry/internal/ui"
	"github.com/srjwebster/tonight-telemetry/internal/updater"
)

var version = "0.1.0"

func main() {
	gameAddr := flag.String("game", "127.0.0.1:2942", "Star Citizen local gRPC telemetry address")
	listenAddr := flag.String("listen", "127.0.0.1:2943", "Local HTTP/WebSocket address for the web app")
	passphraseFlag := flag.String("passphrase", "", "Star Citizen telemetry passphrase (defaults to SC_TELEMETRY_PASSPHRASE, saved override, or game profile)")
	allowOrigin := flag.String("allow-origin", "", "Comma-separated extra browser origins to allow (or * for any)")
	siteURL := flag.String("site", server.DefaultSiteURL, "Tonight in the Verse URL opened by the applet")
	mockMode := flag.Bool("mock", false, "Emit simulated Star Citizen telemetry instead of dialing the game")
	logFrames := flag.Bool("log-frames", false, "Log distilled telemetry changes to stdout")
	headless := flag.Bool("headless", false, "Run without a window or tray icon (CLI mode)")
	minimized := flag.Bool("minimized", false, "Start hidden in the system tray")
	noAutoUpdate := flag.Bool("no-auto-update", false, "Disable automatic update downloads from GitHub Releases")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("tonight-telemetry %s\n", version)
		return
	}

	updater.CleanupOld("")
	logger := log.New(os.Stdout, "[telemetry] ", log.LstdFlags)

	passFlagOrEnv := strings.TrimSpace(*passphraseFlag)
	if passFlagOrEnv == "" {
		passFlagOrEnv = strings.TrimSpace(os.Getenv("SC_TELEMETRY_PASSPHRASE"))
	}

	var currentPass func() string
	grpcSrc := &hub.GRPCSource{
		Address: *gameAddr,
		PassphraseFunc: func() string {
			if currentPass != nil {
				return currentPass()
			}
			return ""
		},
	}

	var source hub.StreamSource = grpcSrc
	if *mockMode {
		source = &hub.MockSource{Interval: 2 * time.Second}
	}

	h := hub.New(source, hub.Options{
		HelperVersion: version,
		OnLog: func(msg string) {
			logger.Println(msg)
		},
	})

	var extras []string
	if *allowOrigin != "" {
		extras = strings.Split(*allowOrigin, ",")
	}
	srv := server.New(h, *gameAddr, *listenAddr, extras)
	srv.SetFlagPassphrase(passFlagOrEnv)
	currentPass = srv.CurrentPassphrase
	httpServer := &http.Server{
		Addr:              *listenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var hiddenFlag atomic.Bool
	hiddenFlag.Store(*minimized)

	upd := updater.New(updater.Options{
		CurrentVersion: version,
		AutoUpdate:     !*noAutoUpdate,
		IsHidden:       func() bool { return hiddenFlag.Load() },
		OnRestart:      stop,
		OnLog: func(msg string) {
			logger.Println(msg)
		},
	})
	srv.SetUpdater(upd)

	go h.Run(ctx)
	go upd.Run(ctx)

	if *logFrames {
		go func() {
			ch, unsub := h.Subscribe()
			defer unsub()
			for {
				select {
				case <-ctx.Done():
					return
				case s, ok := <-ch:
					if !ok {
						return
					}
					loc := "-"
					if s.Location != nil && s.Location.Place != nil {
						loc = *s.Location.Place
					}
					ship := "-"
					if s.Ship != nil && s.Ship.ClassName != nil {
						ship = *s.Ship.ClassName
					}
					logger.Printf("connected=%v loc=%q ship=%q cs=%v uec=%v", s.GameConnected, loc, ship, ptrUint(s.CrimeStat), ptrInt64(s.UecBalance))
				}
			}
		}()
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	useGUI := runtime.GOOS == "windows" && !*headless
	if useGUI {
		go func() {
			if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Printf("failed to listen on %s: %v", *listenAddr, err)
				stop()
			}
		}()
		ui.RunGUI(ctx, stop, h, upd, "http://"+*listenAddr+"/", *siteURL, *minimized, &hiddenFlag)
		return
	}

	fmt.Printf("Tonight in the Verse · Telemetry Helper v%s\n", version)
	if *mockMode {
		fmt.Printf("  Mode:      mock telemetry\n")
	} else {
		fmt.Printf("  Game gRPC: %s\n", *gameAddr)
	}
	fmt.Printf("  WebSocket: ws://%s/ws\n", *listenAddr)
	fmt.Printf("  Status:    http://%s/\n", *listenAddr)
	fmt.Printf("  Tip:       In Star Citizen 5.0+, turn on Game Telemetry in Options > Comms, FOIP, VR & Head Tracking.\n")
	fmt.Printf("             Leave this window open while you play (Ctrl+C to stop).\n\n")

	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatalf("failed to listen on %s: %v", *listenAddr, err)
	}
}

func ptrUint(p *uint32) any {
	if p == nil {
		return nil
	}
	return *p
}

func ptrInt64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
