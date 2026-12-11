//go:build windows

package scconfig

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	wmSettingChange = 0x001A
	hwndBroadcast   = 0xFFFF
	smtoAbortIfHung = 0x0002
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procSendMessageTimeout = user32.NewProc("SendMessageTimeoutW")
)

func readRegistryString(root registry.Key, path, name string) (string, bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(name)
	if err != nil {
		return "", false
	}
	return val, true
}

func inspectEnv() EnvStatus {
	st := EnvStatus{
		Variable:   EnvVarName,
		CanPersist: true,
	}

	if v, ok := readRegistryString(registry.CURRENT_USER, `Environment`, EnvVarName); ok {
		st.UserValue = v
	}
	if v, ok := readRegistryString(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, EnvVarName); ok {
		st.SystemValue = v
	}
	if v, ok := os.LookupEnv(EnvVarName); ok {
		st.ProcessValue = v
	}

	switch {
	case st.UserValue != "":
		st.Value = st.UserValue
		st.Source = "user"
	case st.SystemValue != "":
		st.Value = st.SystemValue
		st.Source = "system"
	case st.ProcessValue != "":
		st.Value = st.ProcessValue
		st.Source = "process"
	}

	st.Enabled = isTruthy(st.Value)
	return st
}

// SetEnvTelemetry sets or unsets GRPC_CLIENT_SERVER_ENABLED in HKCU\Environment and current process.
func SetEnvTelemetry(enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if enabled {
		if err := k.SetStringValue(EnvVarName, "true"); err != nil {
			return err
		}
		_ = os.Setenv(EnvVarName, "true")
	} else {
		if err := k.DeleteValue(EnvVarName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		_ = os.Unsetenv(EnvVarName)
	}

	broadcastEnvChange()
	return nil
}

func broadcastEnvChange() {
	envPtr, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = procSendMessageTimeout.Call(
		uintptr(hwndBroadcast),
		uintptr(wmSettingChange),
		0,
		uintptr(unsafe.Pointer(envPtr)),
		uintptr(smtoAbortIfHung),
		uintptr(2000),
		uintptr(unsafe.Pointer(&result)),
	)
}

func discoverWindowsRoots() []string {
	var roots []string

	// Check uninstall / RSI registry entries for install location.
	regChecks := []struct {
		root registry.Key
		path string
		val  string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\81bfc699-f883-50c7-b674-2483b6baae23`, "InstallLocation"},
		{registry.CURRENT_USER, `Software\Roberts Space Industries\StarCitizen`, "InstallDir"},
		{registry.LOCAL_MACHINE, `SOFTWARE\Roberts Space Industries\StarCitizen`, "InstallDir"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Roberts Space Industries\StarCitizen`, "InstallDir"},
	}
	for _, rc := range regChecks {
		if v, ok := readRegistryString(rc.root, rc.path, rc.val); ok && v != "" {
			if strings.Contains(strings.ToLower(v), "starcitizen") {
				roots = append(roots, v)
			} else {
				roots = append(roots, filepath.Join(v, "StarCitizen"))
			}
		}
	}

	// Scan common Star Citizen library locations across fixed drive letters.
	for drive := 'C'; drive <= 'Z'; drive++ {
		prefix := string(drive) + `:\`
		if _, err := os.Stat(prefix); err != nil {
			continue
		}
		roots = append(roots,
			filepath.Join(prefix, "Program Files", "Roberts Space Industries", "StarCitizen"),
			filepath.Join(prefix, "Roberts Space Industries", "StarCitizen"),
			filepath.Join(prefix, "Games", "Roberts Space Industries", "StarCitizen"),
			filepath.Join(prefix, "Games", "StarCitizen"),
			filepath.Join(prefix, "StarCitizen"),
		)
	}
	return roots
}
