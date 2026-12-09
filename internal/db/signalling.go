package db

import (
	"context"
	"fmt"
)

type SignallingMessageSettings struct {
	Enabled       bool
	RetentionDays int
	MaxSizeGB     int
}

func (d *DB) GetSignallingMessageSettings(ctx context.Context) (s SignallingMessageSettings, err error) {
	ctx, done := d.observe(ctx, "GetSignallingMessageSettings", poolRead)
	defer done(&err)

	err = d.reader().QueryRowContext(ctx,
		`SELECT enabled, retention_days, max_size_gb FROM signalling_message_settings WHERE id = 1`).
		Scan(&s.Enabled, &s.RetentionDays, &s.MaxSizeGB)
	if err != nil {
		return SignallingMessageSettings{}, fmt.Errorf("get signalling message settings: %w", err)
	}

	return s, nil
}

func (d *DB) UpdateSignallingMessageSettings(ctx context.Context, s SignallingMessageSettings) (err error) {
	ctx, done := d.observe(ctx, "UpdateSignallingMessageSettings", poolWrite)
	defer done(&err)

	return d.exec(ctx, "update signalling message settings", func(tx querier) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE signalling_message_settings SET enabled = ?, retention_days = ?, max_size_gb = ? WHERE id = 1`,
			s.Enabled, s.RetentionDays, s.MaxSizeGB)
		if err != nil {
			return err
		}

		return checkAffected(res)
	})
}
