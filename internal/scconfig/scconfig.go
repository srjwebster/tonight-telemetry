package scconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

const (
	EnvVarName    = "GRPC_CLIENT_SERVER_ENABLED"
	UserCfgKey    = "server.game.telemetry.enabled"
	UserCfgName   = "user.cfg"
	MaxCfgSize    = 1024 * 1024
)

// EnvStatus describes the 4.10.3 environment variable telemetry state.
type EnvStatus struct {
	Variable     string `json:"variable"`
	Enabled      bool   `json:"enabled"`
	Value        string `json:"value"`
	Source       string `json:"source"`
	UserValue    string `json:"userValue,omitempty"`
	SystemValue  string `json:"systemValue,omitempty"`
	ProcessValue string `json:"processValue,omitempty"`
	CanPersist   bool   `json:"canPersist"`
}

// ConfigChannel describes one Star Citizen channel's user.cfg telemetry state.
type ConfigChannel struct {
	Channel    string `json:"channel"`
	Dir        string `json:"dir"`
	ConfigPath string `json:"configPath"`
	Exists     bool   `json:"exists"`
	Enabled    bool   `json:"enabled"`
	Value      string `json:"value,omitempty"`
}

// Status aggregates 4.10.3 environment and 5.0.0 user.cfg telemetry status.
type Status struct {
	Env     EnvStatus       `json:"env"`
	Configs []ConfigChannel `json:"configs"`
}

// Inspect checks both the 4.10.3 environment variable and 5.0.0 user.cfg files.
func Inspect(customPath string) Status {
	return Status{
		Env:     inspectEnv(),
		Configs: DiscoverChannels(customPath),
	}
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true":
		return true
	default:
		return false
	}
}

// ParseUserCfgTelemetry parses a CryEngine/StarEngine user.cfg for server.game.telemetry.enabled.
func ParseUserCfgTelemetry(content string) (value string, enabled bool, found bool) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "--") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		if !strings.EqualFold(key, UserCfgKey) {
			continue
		}
		val := strings.TrimSpace(line[idx+1:])
		// Strip inline comments if present (e.g. "1 ; comment" or "1 -- comment").
		for _, cmt := range []string{"--", ";", "#"} {
			if cIdx := strings.Index(val, cmt); cIdx >= 0 {
				val = strings.TrimSpace(val[:cIdx])
			}
		}
		value = val
		enabled = isTruthy(val)
		found = true
	}
	return value, enabled, found
}

// SetUserCfgTelemetry updates or removes server.game.telemetry.enabled in user.cfg content.
func SetUserCfgTelemetry(content string, enabled bool) string {
	newline := "\n"
	if strings.Contains(content, "\r\n") || (content == "" && runtime.GOOS == "windows") {
		newline = "\r\n"
	}

	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	var rawLines []string
	if normalized != "" {
		rawLines = strings.Split(normalized, "\n")
		// Avoid duplicating trailing empty element from trailing newline.
		if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
			rawLines = rawLines[:len(rawLines)-1]
		}
	}

	out := make([]string, 0, len(rawLines)+1)
	replaced := false
	for _, raw := range rawLines {
		trimmed := strings.TrimSpace(raw)
		isMatch := false
		if trimmed != "" && !strings.HasPrefix(trimmed, "--") && !strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, ";") {
			if idx := strings.IndexByte(trimmed, '='); idx >= 0 {
				key := strings.TrimSpace(trimmed[:idx])
				if strings.EqualFold(key, UserCfgKey) {
					isMatch = true
				}
			}
		}
		if isMatch {
			if enabled && !replaced {
				out = append(out, UserCfgKey+"=1")
				replaced = true
			}
			// If !enabled or duplicate, drop the line.
			continue
		}
		out = append(out, raw)
	}

	if enabled && !replaced {
		out = append(out, UserCfgKey+"=1")
	}

	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, newline) + newline
}

// InspectUserCfg reads a user.cfg path and returns its ConfigChannel status.
func InspectUserCfg(path string) ConfigChannel {
	clean := filepath.Clean(path)
	if !strings.EqualFold(filepath.Base(clean), UserCfgName) {
		clean = filepath.Join(clean, UserCfgName)
	}
	dir := filepath.Dir(clean)
	channel := filepath.Base(dir)
	if channel == "." || channel == "" || channel == string(filepath.Separator) {
		channel = "Custom"
	}

	ch := ConfigChannel{
		Channel:    channel,
		Dir:        dir,
		ConfigPath: clean,
	}

	info, err := os.Stat(clean)
	if err != nil || info.IsDir() || info.Size() > MaxCfgSize {
		return ch
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return ch
	}
	ch.Exists = true
	val, en, found := ParseUserCfgTelemetry(string(data))
	if found {
		ch.Value = val
		ch.Enabled = en
	}
	return ch
}

// UpdateUserCfg sets or unsets server.game.telemetry.enabled in the specified user.cfg (or channel dir).
func UpdateUserCfg(path string, enabled bool) error {
	clean := filepath.Clean(path)
	if !strings.EqualFold(filepath.Base(clean), UserCfgName) {
		clean = filepath.Join(clean, UserCfgName)
	}
	var existing string
	if data, err := os.ReadFile(clean); err == nil {
		existing = string(data)
	} else if !os.IsNotExist(err) {
		return err
	}
	updated := SetUserCfgTelemetry(existing, enabled)
	return os.WriteFile(clean, []byte(updated), 0o644)
}

// DiscoverChannels finds Star Citizen channels on disk (plus an optional custom path).
func DiscoverChannels(customPath string) []ConfigChannel {
	roots := discoverRootDirs()
	seen := make(map[string]struct{})
	out := make([]ConfigChannel, 0)

	addChannel := func(ch ConfigChannel) {
		key := ch.ConfigPath
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, ch)
	}

	for _, root := range roots {
		for _, chDir := range scanRootForChannels(root) {
			addChannel(InspectUserCfg(filepath.Join(chDir, UserCfgName)))
		}
	}

	if cp := strings.TrimSpace(customPath); cp != "" {
		clean := filepath.Clean(cp)
		if strings.EqualFold(filepath.Base(clean), UserCfgName) {
			addChannel(InspectUserCfg(clean))
		} else if info, err := os.Stat(clean); err == nil && info.IsDir() {
			subChannels := scanRootForChannels(clean)
			if len(subChannels) > 0 {
				for _, chDir := range subChannels {
					addChannel(InspectUserCfg(filepath.Join(chDir, UserCfgName)))
				}
			} else {
				addChannel(InspectUserCfg(filepath.Join(clean, UserCfgName)))
			}
		} else {
			addChannel(InspectUserCfg(clean))
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		return channelPriority(out[i].Channel) < channelPriority(out[j].Channel)
	})
	return out
}

func channelPriority(name string) int {
	switch strings.ToUpper(name) {
	case "LIVE":
		return 0
	case "PTU":
		return 1
	case "EPTU":
		return 2
	case "TECH-PREVIEW":
		return 3
	case "4.0_PREVIEW":
		return 4
	default:
		return 10
	}
}

func scanRootForChannels(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		full := filepath.Join(root, e.Name())
		if isStarCitizenChannelDir(full, e.Name()) {
			dirs = append(dirs, full)
		}
	}
	return dirs
}

func isStarCitizenChannelDir(dir, name string) bool {
	for _, marker := range []string{"Data.p4k", "Bin64", UserCfgName, "Game.log"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	switch strings.ToUpper(name) {
	case "LIVE", "PTU", "EPTU", "TECH-PREVIEW", "4.0_PREVIEW":
		return true
	}
	return false
}

func discoverRootDirs() []string {
	var candidates []string
	candidates = append(candidates, discoverRSILauncherRoots()...)
	candidates = append(candidates, discoverWindowsRoots()...)

	seen := make(map[string]struct{})
	var valid []string
	for _, c := range candidates {
		if c == "" {
			continue
		}
		clean := filepath.Clean(c)
		key := clean
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[key] = struct{}{}
			valid = append(valid, clean)
		}
	}
	return valid
}

var starCitizenPathRe = regexp.MustCompile(`(?i)([a-z]:[\\/][^"'\r\n<>|*?]+?[\\/]StarCitizen)`)

func discoverRSILauncherRoots() []string {
	appData, err := os.UserConfigDir()
	if err != nil || appData == "" {
		return nil
	}
	launcherDir := filepath.Join(appData, "rsilauncher")
	var roots []string

	for _, name := range []string{"settings.json", "config.json"} {
		p := filepath.Join(launcherDir, name)
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var raw any
		if json.Unmarshal(data, &raw) == nil {
			extractStarCitizenStrings(raw, &roots)
		}
		for _, m := range starCitizenPathRe.FindAllString(string(data), -1) {
			roots = append(roots, m)
		}
	}

	if data, err := os.ReadFile(filepath.Join(launcherDir, "log.log")); err == nil {
		for _, m := range starCitizenPathRe.FindAllString(string(data), -1) {
			roots = append(roots, m)
		}
	}
	return roots
}

func extractStarCitizenStrings(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		if strings.Contains(strings.ToLower(x), "starcitizen") {
			*out = append(*out, x)
			*out = append(*out, filepath.Join(x, "StarCitizen"))
		} else if info, err := os.Stat(filepath.Join(x, "StarCitizen")); err == nil && info.IsDir() {
			*out = append(*out, filepath.Join(x, "StarCitizen"))
		}
	case []any:
		for _, item := range x {
			extractStarCitizenStrings(item, out)
		}
	case map[string]any:
		for _, val := range x {
			extractStarCitizenStrings(val, out)
		}
	}
}
