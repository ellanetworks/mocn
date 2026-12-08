package db

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/ellanetworks/mocn/internal/encryption"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	poolWrite = "write"
	poolRead  = "read"
)

type metrics struct {
	duration *prometheus.HistogramVec
	errors   *prometheus.CounterVec

	undecryptable prometheus.Counter
}

func newMetrics() metrics {
	m := metrics{
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:                            "ellamocn_database_query_duration_seconds",
			Help:                            "Duration of database calls, statements, transaction and row scanning included, by connection pool.",
			Buckets:                         []float64{.0001, .00025, .0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 5},
			NativeHistogramBucketFactor:     1.1,
			NativeHistogramMaxBucketNumber:  100,
			NativeHistogramMinResetDuration: time.Hour,
		}, []string{"pool"}),
		errors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "ellamocn_database_query_errors_total",
			Help: "Database calls that failed, by connection pool. A record not found, in conflict or rejected as invalid is a result, not a failure.",
		}, []string{"pool"}),
		undecryptable: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "ellamocn_encryption_undecryptable_reads_total",
			Help: "Reads of secrets that cannot be decrypted. The secret is left out.",
		}),
	}

	for _, pool := range []string{poolWrite, poolRead} {
		m.duration.WithLabelValues(pool)
		m.errors.WithLabelValues(pool)
	}

	return m
}

func (d *DB) observe(ctx context.Context, method, pool string) (context.Context, func(*error)) {
	span := trace.SpanFromContext(ctx)
	if span.SpanContext().IsValid() {
		ctx, span = d.tracer.Start(ctx, "db."+method,
			trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(poolKey.String(pool)))
	}

	start := time.Now()

	return ctx, func(err *error) {
		elapsed := time.Since(start).Seconds()

		if sc := span.SpanContext(); sc.IsSampled() {
			d.metrics.duration.WithLabelValues(pool).(prometheus.ExemplarObserver).ObserveWithExemplar(elapsed,
				prometheus.Labels{"trace_id": sc.TraceID().String(), "span_id": sc.SpanID().String()})
		} else {
			d.metrics.duration.WithLabelValues(pool).Observe(elapsed)
		}

		if failed(*err) {
			d.metrics.errors.WithLabelValues(pool).Inc()
			span.SetAttributes(errorType(*err))
			span.SetStatus(codes.Error, "")
		}

		span.End()
	}
}

func failed(err error) bool {
	return err != nil && !slices.ContainsFunc(outcomes, func(o error) bool { return errors.Is(err, o) })
}

var outcomes = []error{
	ErrNotFound, ErrDuplicate, ErrLastPasswordAdmin, ErrTooManyUsers, ErrNoPassword, ErrForeignPLMN, ErrTooManyPLMNs,
	ErrInvalid, ErrConstraintCheck, ErrKeysChanged, ErrKeyChange, encryption.ErrLocked,
}

func (d *DB) Collectors() []prometheus.Collector {
	return []prometheus.Collector{
		d.metrics.duration, d.metrics.errors, d.metrics.undecryptable,
		storageCollector{path: d.path},
	}
}

var storageDesc = prometheus.NewDesc(
	"ellamocn_database_storage_bytes",
	"Size of the database on disk, by file: the database and its write-ahead log.",
	[]string{"file"}, nil,
)

type storageCollector struct {
	path string
}

func (c storageCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- storageDesc
}

func (c storageCollector) Collect(ch chan<- prometheus.Metric) {
	for _, f := range []struct{ label, path string }{
		{"main", c.path}, {"wal", c.path + "-wal"},
	} {
		size, err := fileSize(f.path)
		if err != nil {
			ch <- prometheus.NewInvalidMetric(storageDesc, err)
			continue
		}

		ch <- prometheus.MustNewConstMetric(storageDesc, prometheus.GaugeValue, float64(size), f.label)
	}
}

func fileSize(path string) (int64, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}

	if err != nil {
		return 0, err
	}

	return fi.Size(), nil
}
