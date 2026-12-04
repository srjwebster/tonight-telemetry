//go:build !windows

package ui

import (
	"context"
	"sync/atomic"

	"github.com/srjwebster/tonight-telemetry/internal/hub"
	"github.com/srjwebster/tonight-telemetry/internal/updater"
)

func RunGUI(ctx context.Context, _ context.CancelFunc, _ *hub.Hub, _ *updater.Updater, _, _ string, _ bool, _ *atomic.Bool) {
	<-ctx.Done()
}
