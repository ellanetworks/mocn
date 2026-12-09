package server

import (
	"context"
	"log/slog"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/gtpu"
	"github.com/ellanetworks/mocn/internal/traffic"
)

func startLedger(ctx context.Context, database *db.DB, plane *gtpu.Plane, enabled bool, logger *slog.Logger,
) (*traffic.Ledger, func()) {
	ledger := traffic.New(traffic.Config{Store: database, Usage: plane.DrainUsage, Logger: logger})

	if !enabled {
		return ledger, func() {}
	}

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})

	go func() {
		defer close(done)

		ledger.Run(runCtx)
	}()

	return ledger, func() {
		cancel()
		<-done
	}
}
