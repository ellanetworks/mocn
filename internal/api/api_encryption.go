package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
)

var (
	ErrInvalidBackup      = errors.New("invalid backup")
	ErrUnrestorableBackup = errors.New("this node cannot restore the backup")
)

type Encryption interface {
	Locked() bool
	RotateKeys(ctx context.Context) (term uint32, err error)
	Backup(ctx context.Context, w io.Writer) error
	Restore(ctx context.Context, r io.Reader) error
}

func noEncryption(w http.ResponseWriter, r *http.Request, cfg Config) bool {
	if cfg.Encryption != nil {
		return false
	}

	writeError(r.Context(), w, http.StatusServiceUnavailable, "Encryption at rest is not available", nil, cfg.Logger)

	return true
}

func rotateEncryptionKeys(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if noEncryption(w, r, cfg) {
			return
		}

		term, err := cfg.Encryption.RotateKeys(r.Context())

		switch {
		case errors.Is(err, db.ErrKeyChange):
			writeError(r.Context(), w, http.StatusConflict, "An encryption key change is in progress: rotate the keys after it",
				err, cfg.Logger)

			return
		case errors.Is(err, db.ErrKeysChanged):
			writeError(r.Context(), w, http.StatusConflict, "The encryption keys changed meanwhile, retry", err, cfg.Logger)
			return
		case err != nil:
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to rotate the encryption keys", err, cfg.Logger)
			return
		}

		p, _ := principalFrom(r.Context())
		a.audit(r, "rotate_encryption_keys", p.Email, fmt.Sprintf("Encryption keys rotated to term %d", term))
		writeResponse(r.Context(), w, successResponse{Message: "Encryption keys rotated"}, http.StatusOK, cfg.Logger)
	})
}

func backup(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if noEncryption(w, r, cfg) {
			return
		}

		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

		p, _ := principalFrom(r.Context())
		name := fmt.Sprintf("mocn-backup-%s.tar.gz", cfg.Now().UTC().Format("20060102T150405Z"))

		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)

		if err := cfg.Encryption.Backup(r.Context(), w); err != nil {
			cfg.Logger.ErrorContext(r.Context(), "failed to back up the database", slog.Any("error", err))
			panic(http.ErrAbortHandler)
		}

		a.audit(r, "backup", p.Email, "Database backed up")
	})
}

const maxBackupSize = 1 << 30

func restore(a *auth) http.Handler {
	cfg := a.cfg

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if noEncryption(w, r, cfg) {
			return
		}

		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Time{})
		_ = rc.SetWriteDeadline(time.Time{})

		err := cfg.Encryption.Restore(r.Context(), http.MaxBytesReader(w, r.Body, maxBackupSize))
		p, _ := principalFrom(r.Context())

		if err != nil {
			a.audit(r, "restore", p.Email, "Failed to restore the database from a backup: "+restoreFailure(err))
		}

		switch {
		case errors.Is(err, ErrInvalidBackup):
			writeError(r.Context(), w, http.StatusBadRequest, err.Error(), err, cfg.Logger)
			return
		case errors.Is(err, ErrUnrestorableBackup):
			writeError(r.Context(), w, http.StatusConflict, err.Error(), err, cfg.Logger)
			return
		case err != nil:
			writeError(r.Context(), w, http.StatusInternalServerError, "Failed to restore the backup", err, cfg.Logger)
			return
		}

		a.audit(r, "restore", p.Email, "Database restored from a backup")
		writeResponse(r.Context(), w, successResponse{Message: "Backup restored successfully"}, http.StatusOK, cfg.Logger)
	})
}

func restoreFailure(err error) string {
	switch {
	case errors.Is(err, ErrInvalidBackup), errors.Is(err, ErrUnrestorableBackup):
		return err.Error()
	case errors.Is(err, encryption.ErrLocked):
		return "the encryption keys are locked"
	default:
		return "internal error"
	}
}
