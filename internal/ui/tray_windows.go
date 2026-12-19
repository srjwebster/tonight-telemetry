//go:build windows

package ui

import (
	"context"
	_ "embed"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/energye/systray"
	"github.com/jchv/go-webview2"
	"github.com/srjwebster/tonight-telemetry/internal/hub"
	"github.com/srjwebster/tonight-telemetry/internal/updater"
)

//go:embed icon.ico
var iconICO []byte

const (
	swHide        = 0
	swShow        = 5
	swRestore     = 9
	gwlWndProc    = ^uintptr(3) // -4 (GWLP_WNDPROC)
	wmSize        = 0x0005
	wmClose       = 0x0010
	wmSetIcon     = 0x0080
	wmSysCommand  = 0x0112
	scMinimize    = 0xF020
	sizeMinimized = 1
	iconSmall     = 0
	iconBig       = 1
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetWindowLongPtrW   = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW     = user32.NewProc("CallWindowProcW")
	procSendMessageW        = user32.NewProc("SendMessageW")
	procCreateIconFromResEx = user32.NewProc("CreateIconFromResourceEx")
)

var (
	activeHWND    uintptr
	origWndProc   uintptr
	hiddenFlagRef *atomic.Bool
)

func wndProcCallback(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmClose:
		if hiddenFlagRef != nil {
			hiddenFlagRef.Store(true)
		}
		procShowWindow.Call(hwnd, swHide)
		return 0
	case wmSysCommand:
		if (wParam & 0xFFF0) == scMinimize {
			if hiddenFlagRef != nil {
				hiddenFlagRef.Store(true)
			}
			procShowWindow.Call(hwnd, swHide)
			return 0
		}
	case wmSize:
		if wParam == sizeMinimized {
			if hiddenFlagRef != nil {
				hiddenFlagRef.Store(true)
			}
			procShowWindow.Call(hwnd, swHide)
			return 0
		}
	}
	ret, _, _ := procCallWindowProcW.Call(origWndProc, hwnd, msg, wParam, lParam)
	return ret
}

func setWindowIconFromICO(hwnd uintptr, ico []byte) {
	if len(ico) < 22 {
		return
	}
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	bestIdx := -1
	bestSize := 0
	for i := 0; i < count; i++ {
		off := 6 + i*16
		if off+16 > len(ico) {
			break
		}
		w := int(ico[off])
		if w == 0 {
			w = 256
		}
		if w >= bestSize {
			bestSize = w
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return
	}
	entryOff := 6 + bestIdx*16
	imgSize := int(binary.LittleEndian.Uint32(ico[entryOff+8 : entryOff+12]))
	imgOff := int(binary.LittleEndian.Uint32(ico[entryOff+12 : entryOff+16]))
	if imgOff+imgSize > len(ico) {
		return
	}
	hIcon, _, _ := procCreateIconFromResEx.Call(
		uintptr(unsafe.Pointer(&ico[imgOff])),
		uintptr(imgSize),
		1,
		0x00030000,
		uintptr(bestSize),
		uintptr(bestSize),
		0,
	)
	if hIcon != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hIcon)
		procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIcon)
	}
}

func openBrowser(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// webViewDataPath returns a persistent per-user WebView2 profile folder under
// %LocalAppData%\TonightInTheVerse\WebView2 so localStorage and login sessions
// survive restarts and self-updates.
func webViewDataPath() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return ""
	}
	dir := filepath.Join(base, "TonightInTheVerse", "WebView2")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	return dir
}

func RunGUI(ctx context.Context, cancel context.CancelFunc, h *hub.Hub, u *updater.Updater, localURL, siteURL string, startMinimized bool, hiddenFlag *atomic.Bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		DataPath:  webViewDataPath(),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "Tonight in the Verse",
			Width:  1024,
			Height: 780,
			Center: true,
		},
	})

	var quitting atomic.Bool
	quitAll := func() {
		if quitting.Swap(true) {
			return
		}
		cancel()
		if w != nil {
			w.Dispatch(func() {
				w.Terminate()
			})
		}
		systray.Quit()
	}

	var showWindow func()
	var hideWindow func()

	if w != nil {
		hwnd := uintptr(w.Window())
		activeHWND = hwnd
		hiddenFlagRef = hiddenFlag
		if startMinimized && hiddenFlag != nil {
			hiddenFlag.Store(true)
		}
		setWindowIconFromICO(hwnd, iconICO)
		orig, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlWndProc)
		if orig != 0 {
			origWndProc = orig
			cb := syscall.NewCallback(wndProcCallback)
			procSetWindowLongPtrW.Call(hwnd, gwlWndProc, cb)
		}

		showWindow = func() {
			if hiddenFlag != nil {
				hiddenFlag.Store(false)
			}
			w.Dispatch(func() {
				procShowWindow.Call(hwnd, swRestore)
				procShowWindow.Call(hwnd, swShow)
				procSetForegroundWindow.Call(hwnd)
			})
		}
		hideWindow = func() {
			if hiddenFlag != nil {
				hiddenFlag.Store(true)
			}
			w.Dispatch(func() {
				procShowWindow.Call(hwnd, swHide)
			})
		}

		_ = w.Bind("tvOpenPlanner", func() {
			w.Dispatch(func() { w.Navigate(siteURL) })
		})
		_ = w.Bind("tvOpenTelemetry", func() {
			w.Dispatch(func() { w.Navigate(localURL) })
		})
		_ = w.Bind("tvOpenDetail", func() {
			w.Dispatch(func() { w.Navigate(strings.TrimRight(localURL, "/") + "/detail") })
		})
		_ = w.Bind("tvGetUpdateState", func() any {
			if u == nil {
				return nil
			}
			return u.State()
		})
		_ = w.Bind("tvCheckUpdates", func() bool {
			if u == nil {
				return false
			}
			go func() {
				_ = u.Check(ctx)
			}()
			return true
		})
		_ = w.Bind("tvApplyUpdate", func() bool {
			if u == nil {
				return false
			}
			go func() {
				_ = u.Apply(ctx)
			}()
			return true
		})
		_ = w.Bind("tvOpenSite", func() { openBrowser(siteURL) })
		_ = w.Bind("tvHideToTray", func() { hideWindow() })
		_ = w.Bind("tvQuit", func() { quitAll() })
		w.Navigate(siteURL)
		if startMinimized {
			procShowWindow.Call(hwnd, swHide)
		}
	} else {
		showWindow = func() { openBrowser(localURL) }
		hideWindow = func() {}
	}

	onReady := func() {
		systray.SetIcon(iconICO)
		systray.SetTooltip("Tonight in the Verse · Telemetry Helper")

		mStatus := systray.AddMenuItem("Waiting for Star Citizen...", "")
		mStatus.Disable()
		systray.AddSeparator()
		mShow := systray.AddMenuItem("Open planner", "Show Tonight in the Verse")
		mTelemetry := systray.AddMenuItem("Telemetry & updates", "Show local telemetry status and updater")
		mOpen := systray.AddMenuItem("Open in browser", "Open Tonight in the Verse in your default browser")
		mUpdate := systray.AddMenuItem("Check for updates", "Check GitHub Releases for a newer version")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Quit", "Stop the telemetry helper")

		navigateAndShow := func(target string) {
			if w != nil {
				w.Dispatch(func() { w.Navigate(target) })
			}
			showWindow()
		}

		systray.SetOnClick(func(_ systray.IMenu) { showWindow() })
		systray.SetOnDClick(func(_ systray.IMenu) { showWindow() })

		mShow.Click(func() { navigateAndShow(siteURL) })
		mTelemetry.Click(func() { navigateAndShow(localURL) })
		mOpen.Click(func() { openBrowser(siteURL) })
		mUpdate.Click(func() {
			if u == nil {
				return
			}
			go func() {
				st := u.State()
				if st.AvailableVersion != nil && !st.Updating {
					_ = u.Apply(ctx)
				} else {
					_ = u.Check(ctx)
					if st2 := u.State(); st2.AvailableVersion != nil && st2.AutoUpdate {
						_ = u.Apply(ctx)
					}
				}
			}()
		})
		mQuit.Click(func() { quitAll() })

		if u != nil {
			go func() {
				uch, uunsub := u.Subscribe()
				defer uunsub()
				for {
					select {
					case <-ctx.Done():
						return
					case st, ok := <-uch:
						if !ok {
							return
						}
						if st.Updating {
							mUpdate.SetTitle("Updating...")
							mUpdate.Disable()
						} else if st.AvailableVersion != nil {
							mUpdate.SetTitle(fmt.Sprintf("Update to v%s", *st.AvailableVersion))
							mUpdate.Enable()
						} else if st.Checking {
							mUpdate.SetTitle("Checking for updates...")
							mUpdate.Disable()
						} else {
							mUpdate.SetTitle("Check for updates")
							mUpdate.Enable()
						}
					}
				}
			}()
		}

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
					if s.GameConnected {
						loc := "In game"
						if s.Location != nil && s.Location.Place != nil {
							loc = *s.Location.Place
						}
						cs := "Clean"
						if s.CrimeStat != nil && *s.CrimeStat > 0 {
							cs = fmt.Sprintf("CrimeStat %d", *s.CrimeStat)
						}
						mStatus.SetTitle(fmt.Sprintf("Live · %s · %s", loc, cs))
						systray.SetTooltip(fmt.Sprintf("Tonight in the Verse · Live (%s)", loc))
					} else {
						mStatus.SetTitle("Waiting for Star Citizen...")
						systray.SetTooltip("Tonight in the Verse · Waiting for game")
					}
				}
			}
		}()
	}

	onExit := func() {
		cancel()
	}

	if w != nil {
		startTray, endTray := systray.RunWithExternalLoop(onReady, onExit)
		startTray()
		go func() {
			<-ctx.Done()
			if !quitting.Load() {
				quitAll()
			}
		}()
		w.Run()
		endTray()
		w.Destroy()
		return
	}

	// Fallback if WebView2 runtime is missing: run tray only and open browser on click.
	go func() {
		<-ctx.Done()
		systray.Quit()
	}()
	systray.Run(onReady, onExit)
}
