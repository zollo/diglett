package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Platform P6: the same log fields and metric names as zollo_platform.observability
// (the Python apps), so one Grafana dashboard covers them all.

// ServiceName labels every log line and metric.
const ServiceName = "diglett"

const requestIDHeader = "X-Request-ID"

var safeRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// quietPaths are probes and scrapes: no access log line, no request metrics.
var quietPaths = map[string]bool{"/healthz": true, "/metrics": true}

// knownMethods bound the method label: anything else counts as "OTHER".
var knownMethods = map[string]bool{
	http.MethodGet: true, http.MethodHead: true, http.MethodPost: true, http.MethodPut: true,
	http.MethodPatch: true, http.MethodDelete: true, http.MethodOptions: true,
}

// proxyHeaders mark a request that came through the ingress or another proxy.
var proxyHeaders = []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded"}

type ctxKey struct{}

// RequestID returns the request id the middleware stored in ctx, if any.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// NewLogger returns a JSON slog logger writing the platform's line format to w.
func NewLogger(w io.Writer, level slog.Level) *slog.Logger {
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) > 0 {
				return a
			}
			switch a.Key {
			case slog.TimeKey:
				return slog.String("time", a.Value.Time().UTC().Format("2006-01-02T15:04:05.000+00:00"))
			case slog.LevelKey:
				return slog.String("level", strings.ToLower(a.Value.String()))
			case slog.MessageKey:
				return slog.String("message", a.Value.String())
			}
			return a
		},
	})
	return slog.New(requestIDHandler{h}).With("logger", "diglett", "service", ServiceName)
}

// requestIDHandler adds the request id from the record's context.
type requestIDHandler struct{ slog.Handler }

func (h requestIDHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := RequestID(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h requestIDHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return requestIDHandler{h.Handler.WithAttrs(attrs)}
}

func (h requestIDHandler) WithGroup(name string) slog.Handler {
	return requestIDHandler{h.Handler.WithGroup(name)}
}

// SetDefaultLogger makes l the slog default and routes the standard log package
// through it, so every line the process writes is JSON.
func SetDefaultLogger(l *slog.Logger) {
	slog.SetDefault(l)
	log.SetFlags(0)
}

// metrics holds one registry per Server, so tests can build several servers.
type metrics struct {
	registry   *prometheus.Registry
	requests   *prometheus.CounterVec
	duration   *prometheus.HistogramVec
	inProgress *prometheus.GaugeVec
}

func newMetrics() *metrics {
	m := &metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total", Help: "HTTP requests handled.",
		}, []string{"service", "method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request duration in seconds.",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
		}, []string{"service", "method", "route"}),
		inProgress: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "http_requests_in_progress", Help: "HTTP requests being handled.",
		}, []string{"service"}),
	}
	m.registry.MustRegister(
		m.requests, m.duration, m.inProgress,
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return m
}

// handler serves /metrics. The ingress sends every path here and the API is public;
// Prometheus scrapes the pod directly, without forwarding headers.
func (m *metrics) handler() http.Handler {
	h := promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range proxyHeaders {
			if r.Header.Get(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// statusRecorder captures the response status code.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func newRequestID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// observe wraps the mux: request id, one access log line and the request metrics.
// trustedProxy logs the client the proxy in front reports (server.trusted_proxy).
func (m *metrics) observe(next http.Handler, trustedProxy bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if !safeRequestID.MatchString(id) {
			id = newRequestID()
		}
		w.Header().Set(requestIDHeader, id)
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, id))

		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		m.inProgress.WithLabelValues(ServiceName).Inc()
		defer func() {
			m.inProgress.WithLabelValues(ServiceName).Dec()
			if quietPaths[r.URL.Path] {
				return
			}
			elapsed := time.Since(start)
			// The ServeMux records the matched pattern on the request it served.
			route := r.Pattern
			if route == "" {
				route = "<unmatched>"
			}
			// Labels stay bounded: the mux pattern, never the path; a known method or OTHER.
			method := r.Method
			if !knownMethods[method] {
				method = "OTHER"
			}
			m.requests.WithLabelValues(ServiceName, method, route, strconv.Itoa(rec.status)).Inc()
			m.duration.WithLabelValues(ServiceName, method, route).Observe(elapsed.Seconds())
			slog.InfoContext(r.Context(), "request",
				"method", r.Method,
				"route", route,
				"path", r.URL.Path,
				"status", rec.status,
				"client", clientIP(r, trustedProxy),
				"duration_ms", float64(elapsed.Microseconds())/1000,
			)
		}()
		next.ServeHTTP(rec, r)
	})
}

// clientIP is the peer address, or with trustedProxy the last X-Forwarded-For entry:
// the one the proxy in front added. Earlier entries come from the caller and can be forged.
func clientIP(r *http.Request, trustedProxy bool) string {
	if trustedProxy {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			last := xff[len(xff)-1]
			if i := strings.LastIndexByte(last, ','); i >= 0 {
				last = last[i+1:]
			}
			// Anything but a bare IP (a port, "unknown", an obfuscated id) falls back to the peer.
			if ip, err := netip.ParseAddr(strings.TrimSpace(last)); err == nil {
				return ip.String()
			}
		}
	}
	host := r.RemoteAddr
	if i := strings.LastIndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	return strings.Trim(host, "[]")
}
