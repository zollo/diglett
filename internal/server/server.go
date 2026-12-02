// Package server exposes Diglett's HTTP API and embedded web UI.
package server

import (
	"context"
	"io/fs"
	"mime"
	"net/http"
	"time"

	"github.com/zollo/diglett/internal/config"
	"github.com/zollo/diglett/internal/lookup"
)

func init() {
	// Go's built-in MIME table (and distroless images) don't know the web app
	// manifest extension; without this it is served as text/plain.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// Server wires the DNS lookup service to HTTP handlers.
type Server struct {
	cfg     config.Config
	svc     *lookup.Service
	static  fs.FS
	version string
	metrics *metrics
}

// New constructs a Server from configuration, a lookup service and the static
// asset filesystem for the web UI.
func New(cfg config.Config, svc *lookup.Service, static fs.FS, version string) *Server {
	return &Server{cfg: cfg, svc: svc, static: static, version: version, metrics: newMetrics()}
}

// Handler returns the root HTTP handler with all routes registered.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// The API routes come from the same table as the OpenAPI document.
	for _, rt := range apiRoutes {
		mux.HandleFunc(rt.Path, rt.handler(s))
	}
	mux.HandleFunc("GET /openapi.json", s.handleOpenAPI)
	mux.Handle("GET /metrics", s.metrics.handler())

	// Serve the embedded web UI at the root.
	fileServer := http.FileServer(http.FS(s.static))
	mux.Handle("/", fileServer)

	return s.metrics.observe(withCORS(mux), s.cfg.Server.TrustedProxy)
}

// ListenAndServe starts the HTTP server and blocks until ctx is cancelled or an
// error occurs.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}
