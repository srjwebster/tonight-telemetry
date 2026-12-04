package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DefaultReleasesURL = "https://api.github.com/repos/srjwebster/tonight-telemetry/releases/latest"

type State struct {
	CurrentVersion   string  `json:"currentVersion"`
	Checking         bool    `json:"checking"`
	Updating         bool    `json:"updating"`
	AvailableVersion *string `json:"availableVersion"`
	ReleaseURL       *string `json:"releaseUrl"`
	Error            *string `json:"error"`
	AutoUpdate       bool    `json:"autoUpdate"`
	LastCheckedAt    *int64  `json:"lastCheckedAt"`
}

type Options struct {
	CurrentVersion string
	ReleasesURL    string
	AssetName      string
	ExePath        string
	AutoUpdate     bool
	CheckInterval  time.Duration
	InitialDelay   time.Duration
	HTTPClient     *http.Client
	IsHidden       func() bool
	OnRestart      func()
	OnLog          func(string)
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

type Updater struct {
	opts       Options
	mu         sync.RWMutex
	state      State
	assetURL   string
	sumsURL    string
	subs       map[chan State]struct{}
	subsMu     sync.Mutex
}

func New(opts Options) *Updater {
	if opts.ReleasesURL == "" {
		opts.ReleasesURL = DefaultReleasesURL
	}
	if opts.AssetName == "" {
		if runtime.GOOS == "windows" {
			opts.AssetName = "tonight-telemetry.exe"
		} else {
			opts.AssetName = "tonight-telemetry-linux-amd64"
		}
	}
	if opts.ExePath == "" {
		if p, err := os.Executable(); err == nil {
			opts.ExePath = p
		}
	}
	if opts.CheckInterval <= 0 {
		opts.CheckInterval = 6 * time.Hour
	}
	if opts.InitialDelay <= 0 {
		opts.InitialDelay = 4 * time.Second
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	if opts.IsHidden == nil {
		opts.IsHidden = func() bool { return false }
	}
	if opts.OnRestart == nil {
		opts.OnRestart = func() {}
	}
	if opts.OnLog == nil {
		opts.OnLog = func(string) {}
	}
	return &Updater{
		opts: opts,
		state: State{
			CurrentVersion: opts.CurrentVersion,
			AutoUpdate:     opts.AutoUpdate,
		},
		subs: make(map[chan State]struct{}),
	}
}

func CleanupOld(exePath string) {
	if exePath == "" {
		if p, err := os.Executable(); err == nil {
			exePath = p
		}
	}
	if exePath != "" {
		_ = os.Remove(exePath + ".old")
	}
}

func (u *Updater) State() State {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.state
}

func (u *Updater) SetAutoUpdate(on bool) {
	u.mu.Lock()
	u.state.AutoUpdate = on
	s := u.state
	u.mu.Unlock()
	u.broadcast(s)
}

func (u *Updater) Subscribe() (<-chan State, func()) {
	ch := make(chan State, 4)
	u.subsMu.Lock()
	u.subs[ch] = struct{}{}
	u.subsMu.Unlock()
	ch <- u.State()
	return ch, func() {
		u.subsMu.Lock()
		if _, ok := u.subs[ch]; ok {
			delete(u.subs, ch)
			close(ch)
		}
		u.subsMu.Unlock()
	}
}

func (u *Updater) broadcast(s State) {
	u.subsMu.Lock()
	defer u.subsMu.Unlock()
	for ch := range u.subs {
		select {
		case ch <- s:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- s:
			default:
			}
		}
	}
}

func (u *Updater) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(u.opts.InitialDelay):
	}
	u.checkAndMaybeApply(ctx)

	t := time.NewTicker(u.opts.CheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			u.checkAndMaybeApply(ctx)
		}
	}
}

func (u *Updater) checkAndMaybeApply(ctx context.Context) {
	if err := u.Check(ctx); err != nil {
		return
	}
	u.mu.RLock()
	shouldApply := u.state.AutoUpdate && u.state.AvailableVersion != nil && !u.state.Updating
	u.mu.RUnlock()
	if shouldApply {
		_ = u.Apply(ctx)
	}
}

func (u *Updater) Check(ctx context.Context) error {
	u.mu.Lock()
	if u.state.Checking || u.state.Updating {
		u.mu.Unlock()
		return nil
	}
	u.state.Checking = true
	u.state.Error = nil
	s := u.state
	u.mu.Unlock()
	u.broadcast(s)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.opts.ReleasesURL, nil)
	if err != nil {
		return u.failCheck(err.Error())
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "tonight-telemetry/"+u.opts.CurrentVersion)

	resp, err := u.opts.HTTPClient.Do(req)
	if err != nil {
		return u.failCheck("Could not reach GitHub Releases.")
	}
	defer resp.Body.Close()

	now := time.Now().UnixMilli()
	if resp.StatusCode == http.StatusNotFound {
		// Private repo or no published release yet: treat quietly as no update available.
		u.mu.Lock()
		u.state.Checking = false
		u.state.AvailableVersion = nil
		u.state.LastCheckedAt = &now
		s = u.state
		u.mu.Unlock()
		u.broadcast(s)
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return u.failCheck(fmt.Sprintf("Update check returned HTTP %d.", resp.StatusCode))
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return u.failCheck("Could not read release metadata.")
	}

	var assetURL, sumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case u.opts.AssetName:
			assetURL = a.BrowserDownloadURL
		case "SHA256SUMS.txt":
			sumsURL = a.BrowserDownloadURL
		}
	}

	u.mu.Lock()
	u.state.Checking = false
	u.state.LastCheckedAt = &now
	if CompareVersions(u.opts.CurrentVersion, rel.TagName) < 0 && assetURL != "" && sumsURL != "" {
		ver := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
		u.state.AvailableVersion = &ver
		if rel.HTMLURL != "" {
			url := rel.HTMLURL
			u.state.ReleaseURL = &url
		}
		u.assetURL = assetURL
		u.sumsURL = sumsURL
		u.opts.OnLog("Update available: v" + ver)
	} else {
		u.state.AvailableVersion = nil
		u.assetURL = ""
		u.sumsURL = ""
	}
	s = u.state
	u.mu.Unlock()
	u.broadcast(s)
	return nil
}

func (u *Updater) failCheck(msg string) error {
	u.mu.Lock()
	u.state.Checking = false
	u.state.Error = &msg
	s := u.state
	u.mu.Unlock()
	u.broadcast(s)
	return errors.New(msg)
}

func (u *Updater) Apply(ctx context.Context) error {
	u.mu.Lock()
	if u.state.Updating {
		u.mu.Unlock()
		return nil
	}
	assetURL, sumsURL := u.assetURL, u.sumsURL
	if assetURL == "" || sumsURL == "" || u.opts.ExePath == "" {
		u.mu.Unlock()
		return errors.New("no verified update ready")
	}
	u.state.Updating = true
	u.state.Error = nil
	s := u.state
	u.mu.Unlock()
	u.broadcast(s)

	fail := func(msg string) error {
		u.mu.Lock()
		u.state.Updating = false
		u.state.Error = &msg
		s := u.state
		u.mu.Unlock()
		u.broadcast(s)
		return errors.New(msg)
	}

	sumsBody, err := u.fetchBytes(ctx, sumsURL, 64*1024)
	if err != nil {
		return fail("Could not download SHA256SUMS.txt.")
	}
	expectedHash, ok := parseChecksum(string(sumsBody), u.opts.AssetName)
	if !ok {
		return fail("Checksum for " + u.opts.AssetName + " was missing.")
	}

	dir := filepath.Dir(u.opts.ExePath)
	tmpFile, err := os.CreateTemp(dir, "tonight-telemetry-update-*.tmp")
	if err != nil {
		return fail("Update folder is not writable.")
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}

	actualHash, err := u.downloadAndHash(ctx, assetURL, tmpFile)
	if err != nil {
		cleanupTmp()
		return fail("Could not download the new release.")
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fail("Could not save the new release.")
	}
	if !strings.EqualFold(actualHash, expectedHash) {
		_ = os.Remove(tmpPath)
		return fail("Downloaded file checksum did not match.")
	}
	_ = os.Chmod(tmpPath, 0o755)

	oldPath := u.opts.ExePath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(u.opts.ExePath, oldPath); err != nil {
		_ = os.Remove(tmpPath)
		return fail("Could not replace the running helper.")
	}
	if err := os.Rename(tmpPath, u.opts.ExePath); err != nil {
		_ = os.Rename(oldPath, u.opts.ExePath)
		_ = os.Remove(tmpPath)
		return fail("Could not activate the new helper.")
	}

	u.opts.OnLog("Updated to v" + deref(u.State().AvailableVersion) + "; restarting")
	args := filterArgs(os.Args[1:], u.opts.IsHidden())
	cmd := exec.Command(u.opts.ExePath, args...)
	if err := cmd.Start(); err != nil {
		// Keep the new binary on disk; user can relaunch manually.
		return fail("Updated on disk, but could not restart automatically.")
	}

	u.opts.OnRestart()
	return nil
}

func (u *Updater) fetchBytes(ctx context.Context, url string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tonight-telemetry/"+u.opts.CurrentVersion)
	resp, err := u.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func (u *Updater) downloadAndHash(ctx context.Context, url string, dst io.Writer) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "tonight-telemetry/"+u.opts.CurrentVersion)
	resp, err := u.opts.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(resp.Body, 128<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func parseChecksum(sums, assetName string) (string, bool) {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == assetName && len(fields[0]) == 64 {
			return fields[0], true
		}
	}
	return "", false
}

func CompareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseSemver(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out
}

func filterArgs(in []string, hidden bool) []string {
	out := make([]string, 0, len(in)+1)
	for _, a := range in {
		if a == "--minimized" {
			continue
		}
		out = append(out, a)
	}
	if hidden {
		out = append(out, "--minimized")
	}
	return out
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
