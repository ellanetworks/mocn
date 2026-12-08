package db

import (
	"errors"
	"testing"
)

func TestSignallingMessageSettings(t *testing.T) {
	d := openTestDB(t)

	s, err := d.GetSignallingMessageSettings(t.Context())
	if want := (SignallingMessageSettings{Enabled: true, RetentionDays: 7, MaxSizeGB: 40}); err != nil || s != want {
		t.Fatalf("defaults = %+v, %v, want %+v", s, err, want)
	}

	want := SignallingMessageSettings{RetentionDays: 365, MaxSizeGB: 1000}
	if err := d.UpdateSignallingMessageSettings(t.Context(), want); err != nil {
		t.Fatal(err)
	}

	if s, err := d.GetSignallingMessageSettings(t.Context()); err != nil || s != want {
		t.Fatalf("updated = %+v, %v, want %+v", s, err, want)
	}

	for _, bad := range []SignallingMessageSettings{{RetentionDays: 0, MaxSizeGB: 10}, {RetentionDays: 7, MaxSizeGB: 1001}} {
		if err := d.UpdateSignallingMessageSettings(t.Context(), bad); !errors.Is(err, ErrConstraintCheck) {
			t.Errorf("update to %+v: err = %v, want ErrConstraintCheck", bad, err)
		}
	}
}
