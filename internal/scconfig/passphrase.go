package scconfig

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	MaxPassphraseLen   = 128
	PassphraseAttrName = "GameTelemetryPassphrase"
)

var (
	ErrPassphraseTooLong      = errors.New("telemetry passphrase exceeds 128 characters")
	ErrPassphraseNotPrintable = errors.New("telemetry passphrase must contain only printable ASCII characters")
)

// PassphraseLookup describes where a Star Citizen telemetry passphrase was resolved from.
// Passphrase is excluded from JSON and formatted output so secrets never leak.
type PassphraseLookup struct {
	Passphrase string `json:"-"`
	Configured bool   `json:"configured"`
	Source     string `json:"source"` // "flag", "manual", "profile", "none"
	Channel    string `json:"channel,omitempty"`
	File       string `json:"file,omitempty"`
	Err        string `json:"err,omitempty"`
}

func (p PassphraseLookup) String() string {
	masked := ""
	if p.Passphrase != "" {
		masked = "[REDACTED]"
	}
	return fmt.Sprintf("PassphraseLookup{Configured:%v Source:%q Channel:%q File:%q Passphrase:%q Err:%q}",
		p.Configured, p.Source, p.Channel, p.File, masked, p.Err)
}

func (p PassphraseLookup) GoString() string {
	return p.String()
}

// MaskPassphrase returns a fixed mask when a passphrase is set and "" when empty.
func MaskPassphrase(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return "••••-••••"
}

// ValidatePassphrase trims whitespace and enforces printable ASCII (0x20..0x7E) and <= 128 bytes.
func ValidatePassphrase(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		if b < 0x20 || b > 0x7e {
			return "", ErrPassphraseNotPrintable
		}
	}
	if len(trimmed) > MaxPassphraseLen {
		return "", ErrPassphraseTooLong
	}
	return trimmed, nil
}

// ParsePassphraseAttr extracts GameTelemetryPassphrase from a Star Citizen profile attributes.xml.
func ParsePassphraseAttr(xmlContent string) (passphrase string, found bool, err error) {
	dec := xml.NewDecoder(strings.NewReader(xmlContent))
	for {
		tok, tokErr := dec.Token()
		if tokErr != nil {
			// Treat EOF and malformed XML as missing, matching StarDeck's game_install behavior.
			return "", false, nil
		}
		se, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(se.Name.Local, "Attr") {
			continue
		}
		var attrName, attrVal string
		var hasVal bool
		for _, a := range se.Attr {
			if strings.EqualFold(a.Name.Local, "name") {
				attrName = a.Value
			} else if strings.EqualFold(a.Name.Local, "value") {
				attrVal = a.Value
				hasVal = true
			}
		}
		if attrName != PassphraseAttrName {
			continue
		}
		if !hasVal {
			return "", false, nil
		}
		cleaned, vErr := ValidatePassphrase(attrVal)
		if vErr != nil {
			return "", true, vErr
		}
		if cleaned == "" {
			return "", false, nil
		}
		return cleaned, true, nil
	}
}

func findChildFold(dir, target string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), target) {
			return filepath.Join(dir, e.Name()), true
		}
	}
	return "", false
}

// FindProfileFiles returns <channelDir>/USER/Client/<id>/Profiles/default/attributes.xml paths,
// matched case-insensitively and sorted newest modification time first.
func FindProfileFiles(channelDir string) []string {
	userDir, ok := findChildFold(channelDir, "USER")
	if !ok {
		return nil
	}
	clientDir, ok := findChildFold(userDir, "Client")
	if !ok {
		return nil
	}
	clients, err := os.ReadDir(clientDir)
	if err != nil {
		return nil
	}

	type candidate struct {
		path string
		mod  time.Time
	}
	var found []candidate
	for _, c := range clients {
		if !c.IsDir() {
			continue
		}
		profilesDir, ok := findChildFold(filepath.Join(clientDir, c.Name()), "Profiles")
		if !ok {
			continue
		}
		defDir, ok := findChildFold(profilesDir, "default")
		if !ok {
			continue
		}
		attrPath, ok := findChildFold(defDir, "attributes.xml")
		if !ok {
			continue
		}
		info, err := os.Stat(attrPath)
		if err != nil || info.IsDir() {
			continue
		}
		found = append(found, candidate{path: attrPath, mod: info.ModTime()})
	}

	sort.Slice(found, func(i, j int) bool {
		if !found[i].mod.Equal(found[j].mod) {
			return found[i].mod.After(found[j].mod)
		}
		return found[i].path < found[j].path
	})

	out := make([]string, len(found))
	for i, c := range found {
		out[i] = c.path
	}
	return out
}

// DiscoverPassphrase searches discovered Star Citizen channels for a valid GameTelemetryPassphrase.
// When multiple channels have one, the most recently modified attributes.xml wins.
func DiscoverPassphrase(customPath string) PassphraseLookup {
	channels := DiscoverChannels(customPath)
	return discoverPassphraseInChannels(channels)
}

func discoverPassphraseInChannels(channels []ConfigChannel) PassphraseLookup {
	type hit struct {
		lookup PassphraseLookup
		mod    time.Time
		prio   int
	}
	var hits []hit
	var invalidErr string

	for _, ch := range channels {
		for _, file := range FindProfileFiles(ch.Dir) {
			f, err := os.Open(file)
			if err != nil {
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(f, MaxCfgSize))
			info, statErr := f.Stat()
			_ = f.Close()
			if readErr != nil {
				continue
			}
			pass, found, parseErr := ParsePassphraseAttr(string(data))
			if parseErr != nil {
				if invalidErr == "" {
					invalidErr = parseErr.Error()
				}
				continue
			}
			if !found || pass == "" {
				continue
			}
			var mod time.Time
			if statErr == nil {
				mod = info.ModTime()
			}
			hits = append(hits, hit{
				lookup: PassphraseLookup{
					Passphrase: pass,
					Configured: true,
					Source:     "profile",
					Channel:    ch.Channel,
					File:       file,
				},
				mod:  mod,
				prio: channelPriority(ch.Channel),
			})
			break
		}
	}

	if len(hits) > 0 {
		sort.SliceStable(hits, func(i, j int) bool {
			if !hits[i].mod.Equal(hits[j].mod) {
				return hits[i].mod.After(hits[j].mod)
			}
			return hits[i].prio < hits[j].prio
		})
		return hits[0].lookup
	}

	res := PassphraseLookup{Source: "none"}
	if invalidErr != "" {
		res.Err = invalidErr
	}
	return res
}

// ManualPassphrasePath returns the local per-user path for an optional manual passphrase override.
func ManualPassphrasePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return "", errors.New("could not determine user config directory")
	}
	return filepath.Join(dir, "TonightInTheVerse", "passphrase"), nil
}

// LoadManualPassphrase reads and validates any locally saved manual passphrase.
func LoadManualPassphrase() (string, error) {
	p, err := ManualPassphrasePath()
	if err != nil {
		return "", err
	}
	return loadManualPassphraseFrom(p)
}

func loadManualPassphraseFrom(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return ValidatePassphrase(string(data))
}

// SaveManualPassphrase stores or clears a manual passphrase locally with restrictive permissions.
func SaveManualPassphrase(raw string) error {
	p, err := ManualPassphrasePath()
	if err != nil {
		return err
	}
	return saveManualPassphraseTo(p, raw)
}

func saveManualPassphraseTo(path, raw string) error {
	cleaned, err := ValidatePassphrase(raw)
	if err != nil {
		return err
	}
	if cleaned == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(cleaned+"\n"), 0o600)
}

// ResolvePassphrase resolves the active passphrase in precedence: flag/env, manual file, game profile.
func ResolvePassphrase(flagOrEnv, customPath string) PassphraseLookup {
	if cleaned, err := ValidatePassphrase(flagOrEnv); err == nil && cleaned != "" {
		return PassphraseLookup{
			Passphrase: cleaned,
			Configured: true,
			Source:     "flag",
		}
	}
	if manual, err := LoadManualPassphrase(); err == nil && manual != "" {
		return PassphraseLookup{
			Passphrase: manual,
			Configured: true,
			Source:     "manual",
		}
	}
	return DiscoverPassphrase(customPath)
}
