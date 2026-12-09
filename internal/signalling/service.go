package signalling

import (
	"context"
	"errors"

	"github.com/ellanetworks/mocn/internal/db"
)

type SettingsStore interface {
	GetSignallingMessageSettings(ctx context.Context) (db.SignallingMessageSettings, error)
	UpdateSignallingMessageSettings(ctx context.Context, s db.SignallingMessageSettings) error
}

type Service struct {
	settings SettingsStore
	recorder *Recorder
}

func NewService(settings SettingsStore, recorder *Recorder) *Service {
	return &Service{settings: settings, recorder: recorder}
}

func (s *Service) Load(ctx context.Context) error {
	v, err := s.settings.GetSignallingMessageSettings(ctx)
	if err != nil {
		return err
	}

	s.configure(v)

	return nil
}

func (s *Service) configure(v db.SignallingMessageSettings) {
	s.recorder.Configure(v.Enabled, Retention{Days: v.RetentionDays, MaxSizeGB: v.MaxSizeGB})
}

func (s *Service) Settings(ctx context.Context) (db.SignallingMessageSettings, error) {
	return s.settings.GetSignallingMessageSettings(ctx)
}

func (s *Service) UpdateSettings(ctx context.Context, v db.SignallingMessageSettings) error {
	if err := s.settings.UpdateSignallingMessageSettings(ctx, v); err != nil {
		return err
	}

	s.configure(v)

	return nil
}

func (s *Service) StoredBytes(ctx context.Context) (int64, error) {
	n, err := s.recorder.store.Size(ctx)
	if errors.Is(err, ErrUnavailable) {
		return 0, nil
	}

	return n, err
}

func (s *Service) List(ctx context.Context, f Filter, page, perPage int) ([]Group, int, bool, error) {
	return s.recorder.store.List(ctx, f, page, perPage)
}

func (s *Service) Get(ctx context.Context, id int64) (Group, error) {
	return s.recorder.store.Get(ctx, id)
}

func (s *Service) Clear(ctx context.Context) error {
	return s.recorder.store.Clear(ctx)
}
