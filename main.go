// Command diglett is a free, open-source web DNS lookup tool and API, similar
// in spirit to digwebinterface.com. It serves an embedded web UI backed by an
// unauthenticated JSON API for querying multiple hostnames and record types
// across well known public DNS resolvers.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/zollo/diglett/internal/config"
	"github.com/zollo/diglett/internal/lookup"
	"github.com/zollo/diglett/internal/server"
	"github.com/zollo/diglett/web"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	var (
		configPath  = flag.String("config", "", "path to a YAML config file (or set DIGLETT_CONFIG)")
		showVersion = flag.Bool("version", false, "print version and exit")
		openapiPath = flag.String("openapi", "", "write the OpenAPI document to this path and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println("diglett", version)
		return
	}
	if *openapiPath != "" {
		// The committed docs/openapi.json is written with the version "1.0.0" so it
		// doesn't change with every release; the server reports its own.
		if err := os.WriteFile(*openapiPath, server.OpenAPIJSON(server.SpecVersion), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "diglett:", err)
			os.Exit(1)
		}
		return
	}

	// JSON lines on stdout, like every Zollo Platform app.
	server.SetDefaultLogger(server.NewLogger(os.Stdout, slog.LevelInfo))

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("configuration error", "error", err)
		os.Exit(1)
	}

	svc := lookup.NewService(lookup.Options{
		Resolvers:   cfg.Resolvers,
		Defaults:    cfg.ValidDefaults(),
		Timeout:     cfg.Query.Timeout,
		Concurrency: cfg.Query.Concurrency,
	})

	srv := server.New(cfg, svc, web.Static(), version)

	addr := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.Port))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	slog.Info("listening", "version", version, "address", addr, "resolvers", len(cfg.Resolvers))
	if err := srv.ListenAndServe(ctx, addr); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
	slog.Info("shut down cleanly")
}
