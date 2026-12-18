package scconfig

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidatePassphrase(t *testing.T) {
	got, err := ValidatePassphrase("  pilot-vanguard-missile\n")
	if err != nil || got != "pilot-vanguard-missile" {
		t.Fatalf("valid trimmed: got (%q, %v)", got, err)
	}

	got, err = ValidatePassphrase(" \t \r\n ")
	if err != nil || got != "" {
		t.Fatalf("blank: got (%q, %v)", got, err)
	}

	if _, err := ValidatePassphrase("pilot-vänguard"); err == nil {
		t.Fatal("expected non-ASCII passphrase to fail")
	}
	if _, err := ValidatePassphrase("pilot\x07x"); err == nil {
		t.Fatal("expected control character passphrase to fail")
	}

	exact := strings.Repeat("a", MaxPassphraseLen)
	if got, err := ValidatePassphrase(exact); err != nil || got != exact {
		t.Fatalf("exact 128 chars failed: got (%d, %v)", len(got), err)
	}
	if _, err := ValidatePassphrase(exact + "b"); err == nil {
		t.Fatal("expected >128 chars to fail")
	}
}

func TestParsePassphraseAttr(t *testing.T) {
	xmlValid := `<Attributes Version="35">
  <Attr name="Other" value="1"/>
  <Attr name="GameTelemetryPassphrase" value="pilot&amp;vanguard-missile"/>
</Attributes>`
	pass, found, err := ParsePassphraseAttr(xmlValid)
	if err != nil || !found || pass != "pilot&vanguard-missile" {
		t.Fatalf("valid XML: got (%q, %v, %v)", pass, found, err)
	}

	pass, found, err = ParsePassphraseAttr(`<Attributes><Attr name="Other" value="1"/></Attributes>`)
	if err != nil || found || pass != "" {
		t.Fatalf("missing attr: got (%q, %v, %v)", pass, found, err)
	}

	pass, found, err = ParsePassphraseAttr(`<Attributes><Attr name="GameTelemetryPassphrase" value="  "/></Attributes>`)
	if err != nil || found || pass != "" {
		t.Fatalf("empty attr: got (%q, %v, %v)", pass, found, err)
	}

	_, found, err = ParsePassphraseAttr(`<Attributes><Attr name="GameTelemetryPassphrase" value="pilot-é"/></Attributes>`)
	if err == nil || !found {
		t.Fatalf("expected invalid ASCII error, got found=%v err=%v", found, err)
	}

	pass, found, err = ParsePassphraseAttr(`<Attributes><Attr name="Game`)
	if err != nil || found || pass != "" {
		t.Fatalf("malformed XML should read as missing: got (%q, %v, %v)", pass, found, err)
	}
}

func TestDiscoverPassphraseNewestProfileWins(t *testing.T) {
	root := t.TempDir()
	writeProfile := func(rel []string, pass string, age time.Duration) string {
		dir := filepath.Join(append([]string{root}, rel...)...)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "attributes.xml")
		xml := fmt.Sprintf(`<Attributes><Attr name="GameTelemetryPassphrase" value="%s"/></Attributes>`, pass)
		if err := os.WriteFile(file, []byte(xml), 0o644); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(file, when, when); err != nil {
			t.Fatal(err)
		}
		return file
	}

	// Mark LIVE and PTU as Star Citizen channel dirs.
	if err := os.MkdirAll(filepath.Join(root, "LIVE"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "PTU"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(root, "LIVE", "Data.p4k"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "PTU", "Data.p4k"), []byte("x"), 0o644)

	writeProfile([]string{"LIVE", "user", "client", "0", "profiles", "Default"}, "old-live-words", 10*time.Minute)
	newer := writeProfile([]string{"PTU", "USER", "Client", "1", "Profiles", "default"}, "new-ptu-words", 10*time.Second)

	channels := []ConfigChannel{
		{Channel: "LIVE", Dir: filepath.Join(root, "LIVE")},
		{Channel: "PTU", Dir: filepath.Join(root, "PTU")},
	}
	res := discoverPassphraseInChannels(channels)
	if !res.Configured || res.Source != "profile" || res.Channel != "PTU" || res.File != newer || res.Passphrase != "new-ptu-words" {
		t.Fatalf("unexpected discovery result: %+v", res)
	}
	if strings.Contains(fmt.Sprintf("%+v", res), "new-ptu-words") {
		t.Fatal("String()/GoString() leaked passphrase")
	}
}

func TestManualPassphraseRoundTripAndMask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "TonightInTheVerse", "passphrase")
	if got, err := loadManualPassphraseFrom(path); err != nil || got != "" {
		t.Fatalf("missing file: got (%q, %v)", got, err)
	}
	if err := saveManualPassphraseTo(path, "  alpha-bravo-charlie  "); err != nil {
		t.Fatalf("save: %v", err)
	}
	if got, err := loadManualPassphraseFrom(path); err != nil || got != "alpha-bravo-charlie" {
		t.Fatalf("load: got (%q, %v)", got, err)
	}
	if err := saveManualPassphraseTo(path, "   "); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if got, err := loadManualPassphraseFrom(path); err != nil || got != "" {
		t.Fatalf("after clear: got (%q, %v)", got, err)
	}
	if MaskPassphrase("") != "" || MaskPassphrase("secret-one-two") == "secret-one-two" {
		t.Fatal("unexpected MaskPassphrase behavior")
	}
}
