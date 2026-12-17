package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/multica-ai/multica/server/internal/service"
)

func runMemorySweeper(ctx context.Context, memory *service.MemoryService) {
	if memory == nil || memory.DB == nil {
		return
	}
	runPeriodicSweep(ctx, 30*time.Second, func() {
		sweepCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		if _, err := memory.ReconcileAll(sweepCtx); err != nil {
			slog.Warn("organizational memory sweep failed", "error", err)
		}
	})
}
