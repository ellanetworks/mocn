package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/ng"
	"github.com/ellanetworks/mocn/internal/s1"
	"github.com/ellanetworks/mocn/internal/signalling"
)

const signallingFile = "signalling_messages.db"

type signallingRecorder struct {
	recorder *signalling.Recorder
	service  *signalling.Service
}

func startRecorder(ctx context.Context, database *db.DB, dbPath string, logger *slog.Logger) (signallingRecorder,
	func(), error,
) {
	store, err := signalling.Open(ctx, filepath.Join(filepath.Dir(dbPath), signallingFile))
	if err != nil {
		return signallingRecorder{}, nil, err
	}

	recorder, err := signalling.NewRecorder(ctx, signalling.Config{
		Store:        store,
		MessageTypes: map[string]func([]byte) string{signalling.S1AP: s1.MessageType, signalling.NGAP: ng.MessageType},
		Logger:       logger,
	})
	if err != nil {
		return signallingRecorder{}, nil, errors.Join(err, store.Close())
	}

	service := signalling.NewService(database, recorder)
	if err := service.Load(ctx); err != nil {
		return signallingRecorder{}, nil, errors.Join(fmt.Errorf("read the signalling message settings: %w", err),
			store.Close())
	}

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})

	go func() {
		defer close(done)

		recorder.Run(runCtx)
	}()

	stop := func() {
		cancel()
		<-done

		if err := store.Close(); err != nil {
			logger.WarnContext(ctx, "failed to close the signalling messages", slog.Any("error", err))
		}
	}

	return signallingRecorder{recorder: recorder, service: service}, stop, nil
}
