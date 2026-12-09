package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/ellanetworks/core/sctp"
	"github.com/ellanetworks/mocn/internal/api"
	"github.com/ellanetworks/mocn/internal/config"
	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
	"github.com/ellanetworks/mocn/internal/encryption/keymanager"
	"github.com/ellanetworks/mocn/internal/gtpu"
	"github.com/ellanetworks/mocn/internal/ipsec"
	"github.com/ellanetworks/mocn/internal/metrics"
	"github.com/ellanetworks/mocn/internal/ng"
	"github.com/ellanetworks/mocn/internal/oidc"
	"github.com/ellanetworks/mocn/internal/pki"
	"github.com/ellanetworks/mocn/internal/s1"
	"github.com/ellanetworks/mocn/internal/tracing"
	"github.com/ellanetworks/mocn/version"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	versioncollector "github.com/prometheus/client_golang/prometheus/collectors/version"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/crypto/bcrypt"
)

const (
	shutdownTimeout        = 5 * time.Second
	tracingShutdownTimeout = 5 * time.Second
	readHeaderTimeout      = 10 * time.Second
	readTimeout            = 30 * time.Second
	writeTimeout           = 5 * time.Minute
	idleTimeout            = 2 * time.Minute
	maxHeaderBytes         = 64 << 10
	databaseUnavailable    = "the database does not answer"
	CheckDatabase          = "database"
)

type Config struct {
	Listener       net.Listener
	TLS            *tls.Config
	S1Listener     *sctp.Listener
	NGListener     *sctp.Listener
	DBPath         string
	Frontend       fs.FS
	BcryptCost     int
	Telemetry      config.Telemetry
	UserPlane      config.UserPlane
	Encryption     config.Encryption
	TracerProvider trace.TracerProvider
	Logger         *slog.Logger
}

func Run(ctx context.Context, cfg Config) (err error) {
	owned := false

	defer func() {
		if !owned {
			closeListeners(cfg)
		}
	}()

	if c := cfg.BcryptCost; c != 0 && (c < bcrypt.MinCost || c > bcrypt.MaxCost) {
		return fmt.Errorf("bcrypt cost %d is out of range [%d, %d]", c, bcrypt.MinCost, bcrypt.MaxCost)
	}

	tp, shutdownTracing, err := newTracerProvider(ctx, cfg)
	if err != nil {
		return err
	}

	defer func() {
		tracingCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tracingShutdownTimeout)
		defer cancel()

		if err := shutdownTracing(tracingCtx); err != nil {
			cfg.Logger.WarnContext(tracingCtx, "failed to export the last spans", slog.Any("error", err))
		}
	}()

	database, err := db.Open(ctx, cfg.DBPath, db.WithTracerProvider(tp))
	if err != nil {
		return err
	}

	defer func() {
		if cerr := database.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close database: %w", cerr))
		}
	}()

	keys := keymanager.New(database, keyManagerConfig(cfg.Encryption, cfg.DBPath, cfg.Logger))
	keys.Start(ctx)

	var secrets secretsHolder

	if err := secrets.load(ctx, database); err != nil && !errors.Is(err, encryption.ErrLocked) {
		return fmt.Errorf("read the secrets: %w", err)
	}

	oidcSettings, err := database.GetOIDC(ctx)
	if err != nil {
		return fmt.Errorf("read the OIDC settings: %w", err)
	}

	requests := api.NewRequestMetrics()

	m := metrics.New()

	recorder, stopRecorder, err := startRecorder(ctx, database, cfg.DBPath, cfg.Logger)
	if err != nil {
		return err
	}

	defer stopRecorder()

	plane := gtpu.New(gtpu.Config{
		RANAddress: cfg.UserPlane.Address, RANInterface: cfg.UserPlane.Name, Enabled: cfg.UserPlane.Enabled,
		Logger: cfg.Logger,
	})

	if err := plane.Start(ctx); err != nil {
		return err
	}

	userPlane := planeReconciler{plane: plane, db: database}
	if err := userPlane.Reconcile(ctx); err != nil {
		cfg.Logger.ErrorContext(ctx, "failed to apply the user-plane settings of the operators", slog.Any("error", err))
	}

	s1Gateway := s1.New(s1.Config{
		Listener: cfg.S1Listener, Operators: database.ListOperators, Allowlist: database.ListAllowedRadios, Metrics: m, TracerProvider: tp, Logger: cfg.Logger,
		Plane: plane, Recorder: recorder.recorder,
	})

	ngGateway := ng.New(ng.Config{
		Listener: cfg.NGListener, Operators: database.ListOperators, Allowlist: database.ListAllowedRadios, Metrics: m, TracerProvider: tp, Logger: cfg.Logger,
		Plane: plane, Recorder: recorder.recorder,
	})

	ledger, stopLedger := startLedger(ctx, database, plane, cfg.UserPlane.Enabled, cfg.Logger)
	defer stopLedger()

	tunnels := ipsec.New(ipsec.Config{
		Socket: ipsec.DefaultSocket(), Operators: database.ListOperators, Logger: cfg.Logger,
	})

	charon := ipsec.Charon{Path: ipsec.CharonPath, Socket: ipsec.DefaultSocket(), Logger: cfg.Logger}

	if err := tunnels.Reconcile(ctx); err != nil {
		cfg.Logger.ErrorContext(ctx, "failed to set up the IPsec interfaces of the operators", slog.Any("error", err))
	}

	gatewayCtx, stopGateways := context.WithCancel(ctx)
	defer stopGateways()

	var gateways sync.WaitGroup

	gateways.Go(func() { s1Gateway.Run(gatewayCtx) })
	gateways.Go(func() { ngGateway.Run(gatewayCtx) })
	gateways.Go(func() { tunnels.Run(gatewayCtx) })
	gateways.Go(func() { charon.Run(gatewayCtx) })
	gateways.Go(func() { keys.Run(gatewayCtx) })

	defer func() {
		stopGateways()
		gateways.Wait()
	}()

	store := reconciling{DB: database, gateways: []reconciler{tunnels, userPlane, s1Gateway, ngGateway}, logger: cfg.Logger}

	liveOIDC := oidc.NewLive(database, oidcSettings)

	refresh := func(ctx context.Context) {
		if err := secrets.load(ctx, database); err != nil {
			cfg.Logger.WarnContext(ctx, "failed to read the secrets", slog.Any("error", err))
		}

		if err := reloadOIDC(ctx, database, liveOIDC); err != nil {
			cfg.Logger.WarnContext(ctx, "failed to read the OIDC settings", slog.Any("error", err))
		}

		if err := recorder.service.Load(ctx); err != nil {
			cfg.Logger.WarnContext(ctx, "failed to read the signalling message settings", slog.Any("error", err))
		}

		store.reconcile(ctx)
	}

	keys.OnChange(func(bool) { refresh(gatewayCtx) })

	encryptionSvc := &encryptionService{
		db: database, keys: keys, scratch: filepath.Join(filepath.Dir(cfg.DBPath), "scratch"), now: time.Now,
		logger: cfg.Logger, changed: refresh,
	}

	srv := &http.Server{
		Handler: api.NewHandler(api.Config{
			Frontend: cfg.Frontend,
			Ready:    readiness(database, cfg.Logger),
			Metrics: newRegistry(database, requests, append(append(m.Collectors(s1Gateway, ngGateway),
				append(plane.Collectors(), tunnels)...), append(append(keys.Collectors(), recorder.recorder.Collectors()...), ledger.Collectors()...)...)),
			Requests:           requests,
			Auth:               database,
			OIDC:               liveOIDC,
			OIDCCookieKey:      secrets.cookieKey,
			Operators:          store,
			RadioAllowlist:     store,
			Certificates:       store,
			UserPlane:          cfg.UserPlane.Enabled,
			Plane:              plane,
			IPsec:              tunnels,
			S1:                 s1Gateway,
			NG:                 ngGateway,
			SignallingMessages: recorder.service,
			Traffic:            database,
			SecureCookie:       cfg.TLS != nil,
			JWTSecret:          secrets.jwt,
			Encryption:         encryptionSvc,
			EncryptionKey:      cfg.Encryption.Key.Type,
			BcryptCost:         cfg.BcryptCost,
			TracerProvider:     tp,
			Now:                time.Now,
			Logger:             cfg.Logger,
		}),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		TLSConfig:         cfg.TLS,
	}

	served := make(chan error, 1)

	go func() {
		if cfg.TLS != nil {
			served <- srv.ServeTLS(cfg.Listener, "", "")
			return
		}

		served <- srv.Serve(cfg.Listener)
	}()

	owned = true

	v := version.Get()

	s1Address, ngAddress := "", ""
	if cfg.S1Listener != nil {
		s1Address = cfg.S1Listener.Addr().String()
	}

	if cfg.NGListener != nil {
		ngAddress = cfg.NGListener.Addr().String()
	}

	cfg.Logger.InfoContext(ctx, "mocn started", slog.String("version", v.Version), slog.String("revision", v.Revision),
		slog.String("api", cfg.Listener.Addr().String()), slog.Bool("tls", cfg.TLS != nil), slog.String("s1", s1Address),
		slog.String("ng", ngAddress), slog.String("db", cfg.DBPath))

	var failed error

	select {
	case <-ctx.Done():
	case err := <-served:
		failed = fmt.Errorf("serve api: %w", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		cfg.Logger.ErrorContext(shutdownCtx, "api shutdown", slog.Any("error", err))

		if err := srv.Close(); err != nil {
			cfg.Logger.ErrorContext(shutdownCtx, "api close", slog.Any("error", err))
		}
	}

	if failed != nil {
		return failed
	}

	cfg.Logger.InfoContext(shutdownCtx, "mocn stopped")

	return nil
}

func closeListeners(cfg Config) {
	if cfg.Listener != nil {
		_ = cfg.Listener.Close()
	}

	if cfg.S1Listener != nil {
		_ = cfg.S1Listener.Close()
	}

	if cfg.NGListener != nil {
		_ = cfg.NGListener.Close()
	}
}

func newTracerProvider(ctx context.Context, cfg Config) (trace.TracerProvider, func(context.Context) error, error) {
	none := func(context.Context) error { return nil }

	switch {
	case cfg.TracerProvider != nil:
		return cfg.TracerProvider, none, nil
	case !cfg.Telemetry.Enabled:
		return nil, none, nil
	}

	tp, err := tracing.NewProvider(ctx, cfg.Telemetry.OTLPEndpoint, version.Get().Version, cfg.Logger)
	if err != nil {
		return nil, nil, fmt.Errorf("start tracing: %w", err)
	}

	return tp, tp.Shutdown, nil
}

func readiness(database *db.DB, logger *slog.Logger) func(ctx context.Context) []api.Check {
	return func(ctx context.Context) []api.Check {
		check := api.Check{Name: CheckDatabase, OK: true}

		if err := database.Ping(ctx); err != nil {
			logger.WarnContext(ctx, "readiness check failed", slog.String("check", CheckDatabase), slog.Any("error", err))
			check = api.Check{Name: CheckDatabase, Detail: databaseUnavailable}
		}

		return []api.Check{check}
	}
}

func newRegistry(database *db.DB, requests *api.RequestMetrics, gateways []prometheus.Collector) *prometheus.Registry {
	v := version.Get()

	build := prometheus.Labels{"version": v.Version}
	if v.Revision != "" {
		build["revision"] = v.Revision
	}

	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		versioncollector.NewCollector("ellamocn", versioncollector.WithExtraConstLabels(build)),
	)
	registry.MustRegister(database.Collectors()...)
	registry.MustRegister(requests.Collectors()...)
	registry.MustRegister(gateways...)
	registry.MustRegister(pki.ExpiryCollector{Chains: func(ctx context.Context) (map[string]string, error) {
		ops, err := database.ListOperators(ctx)
		if err != nil {
			return nil, err
		}

		chains := make(map[string]string, len(ops))
		for _, o := range ops {
			if o.Certificate != nil {
				chains[o.Name] = o.Certificate.Chain
			}
		}

		return chains, nil
	}})

	return registry
}

type planeReconciler struct {
	plane *gtpu.Plane
	db    *db.DB
}

func (r planeReconciler) Reconcile(ctx context.Context) error {
	ops, err := r.db.ListOperators(ctx)
	if err != nil {
		return err
	}

	out := make([]gtpu.Operator, 0, len(ops))

	for _, o := range ops {
		out = append(out, gtpu.Operator{ID: o.ID, Name: o.Name, Aggregated: o.UserPlane.Aggregation && r.plane.Enabled()})
	}

	return r.plane.SetOperators(out)
}

type reconciler interface {
	Reconcile(ctx context.Context) error
}

type reconciling struct {
	*db.DB
	gateways []reconciler
	logger   *slog.Logger
}

func (r reconciling) reconcile(ctx context.Context) {
	for _, g := range r.gateways {
		if err := g.Reconcile(context.WithoutCancel(ctx)); err != nil {
			r.logger.ErrorContext(ctx, "failed to apply operator changes", slog.Any("error", err))
		}
	}
}

func (r reconciling) CreateOperator(ctx context.Context, o db.Operator) (int64, error) {
	id, err := r.DB.CreateOperator(ctx, o)
	if err == nil {
		r.reconcile(ctx)
	}

	return id, err
}

func (r reconciling) UpdateOperator(ctx context.Context, o db.Operator) error {
	err := r.DB.UpdateOperator(ctx, o)
	if err == nil {
		r.reconcile(ctx)
	}

	return err
}

func (r reconciling) DeleteOperator(ctx context.Context, id int64) error {
	err := r.DB.DeleteOperator(ctx, id)
	if err == nil {
		r.reconcile(ctx)
	}

	return err
}

func (r reconciling) CreateAllowedRadio(ctx context.Context, radio db.AllowedRadio) (int64, error) {
	id, err := r.DB.CreateAllowedRadio(ctx, radio)
	if err == nil {
		r.reconcile(ctx)
	}

	return id, err
}

func (r reconciling) UpdateAllowedRadio(ctx context.Context, radio db.AllowedRadio) error {
	err := r.DB.UpdateAllowedRadio(ctx, radio)
	if err == nil {
		r.reconcile(ctx)
	}

	return err
}

func (r reconciling) DeleteAllowedRadio(ctx context.Context, ref string) error {
	err := r.DB.DeleteAllowedRadio(ctx, ref)
	if err == nil {
		r.reconcile(ctx)
	}

	return err
}

func (r reconciling) SaveIPsecCertificate(ctx context.Context, operatorID int64, c db.OperatorCertificate) error {
	err := r.DB.SaveIPsecCertificate(ctx, operatorID, c)
	if err == nil {
		r.reconcile(ctx)
	}

	return err
}
