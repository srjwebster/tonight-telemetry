//go:build !windows

package ui

import (
	"context"

	"github.com/srjwebster/tonight-telemetry/internal/hub"
)

func RunGUI(ctx context.Context, _ context.CancelFunc, _ *hub.Hub, _, _ string, _ bool) {
	<-ctx.Done()
}
