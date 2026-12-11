//go:build !windows

package scconfig

import "os"

func inspectEnv() EnvStatus {
	st := EnvStatus{
		Variable:   EnvVarName,
		CanPersist: false,
	}
	if v, ok := os.LookupEnv(EnvVarName); ok {
		st.ProcessValue = v
		st.Value = v
		st.Source = "process"
		st.Enabled = isTruthy(v)
	}
	return st
}

// SetEnvTelemetry sets or unsets GRPC_CLIENT_SERVER_ENABLED in the current process environment.
func SetEnvTelemetry(enabled bool) error {
	if enabled {
		return os.Setenv(EnvVarName, "true")
	}
	return os.Unsetenv(EnvVarName)
}

func discoverWindowsRoots() []string {
	return nil
}
