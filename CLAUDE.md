# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

Diglett is a self-hosted web DNS lookup tool and JSON API: many hostnames × record types ×
public resolvers in one request, answers side by side with differences flagged, plus reverse
lookups, `+trace`-style delegation tracing and DNSSEC records. One static Go binary with the UI
embedded; no database. Live at https://diglett.zollo.net.

Diglett is the Zollo Platform's agreed Go exception (small, stateless tool). Keep it in Go; it
still follows the platform's container, CI, review and docs patterns.

## Commands

```bash
make test        # go test -race ./...
make vet         # go vet ./...
make fmt         # gofmt -w . (CI fails on unformatted files)
make run         # go run . on :8080
make build       # static binary with -X main.version
make docker
make openapi     # regenerate docs/openapi.json (go run . -openapi docs/openapi.json)
```

## Architecture

```
main.go               entrypoint, flags (-config, -version, -openapi PATH), JSON logging setup
internal/config       layered config: defaults → YAML (config.example.yaml) → DIGLETT_* env (env wins)
internal/lookup       DNS engine: transports (UDP with TCP fallback, TCP, DoT, DoH), discovery of
                      common record types, PTR, delegation trace, dig-style text output (miekg/dns)
internal/server       net/http mux: /api/lookup (GET|POST), /api/resolvers, /api/types,
                      /api/version, /healthz, /openapi.json, /metrics; serves the embedded UI
  openapi.go          the API route table: registers the routes and generates the OpenAPI
                      3.1 document from it and the Go types (json + desc/openapi tags)
  observability.go    platform logs/metrics (P6): JSON slog lines, X-Request-ID, Prometheus
                      http_* metrics by mux pattern; /metrics is 404 through a proxy
web/                  embed.go + static/ (vanilla HTML/CSS/JS, dark blue theme, icons)
charts/diglett        Helm chart on the zollo-app library chart (`<fullname>-web` Deployment/Service,
                      HPA, PDB, ServiceMonitor); `helm dependency build charts/diglett` first
```

- The UI is only a client of the same JSON API; anything it does must work with `curl`, and
  every query state lives in the URL ("Copy link").
- Safety limits for the public, unauthenticated API: `max_hostnames`, `max_resolvers`,
  per-request concurrency and timeouts in config. Ad-hoc resolvers (`allow_custom_resolvers`)
  must stay **plain DNS servers only**, never arbitrary URLs, or the API becomes an SSRF relay.
- A new API route goes in `apiRoutes` (openapi.go), never straight on the mux, then
  `make openapi`: `TestOpenAPIDocIsCurrent` fails on a stale `docs/openapi.json`. The committed
  document says version 1.0.0 (`SpecVersion`); `/openapi.json` reports the running version.
- Metric and log field names match zollo_platform.observability (the Python apps) so the
  shared Grafana dashboard and alerts work unchanged; don't rename them.
- Container: distroless static, non-root, read-only root filesystem, no capabilities. This is
  the hardening baseline the other Zollo apps are moving to; don't weaken it.

## CI, releases & deployments

`.github/workflows/ci.yml` is assembled from the zollo/platform reusable workflows (`@main`), plus
Diglett's own Go job (gofmt check, vet, race tests, build and a smoke run of the binary), a
multi-arch image build on PRs and the TrueNAS chart lint: `chart-lint` and `security` (gitleaks,
CodeQL go/js/actions) on every PR; on push to `main`, `release` computes the next semver and creates
the GitHub release, `images` builds, scans (Grype), signs and attests `ghcr.io/zollo/diglett`
(amd64 + arm64; build arg `APP_VERSION`), `chart-publish` publishes the chart to
`oci://ghcr.io/zollo/charts/diglett` and the TrueNAS chart is attached to the release. Change
shared CI behaviour in zollo/platform, not here. PR titles must be Conventional Commits
(`pr-title.yml`); squash merge. See CONTRIBUTING.md.

- Deployed by Argo CD from zollo/homelab-k8s `gitops/apps/diglett/{dev,prod}`.
- `deploy/truenas/`: legacy TrueNAS app (being retired, see the Zollo Platform plan).

<!-- zollo-platform:begin (managed by zollo/platform tools/bootstrap; edit there) -->
## Zollo Platform

This repo is one of the Zollo Platform apps; shared patterns, workflows and Claude skills live in
[zollo/platform](https://github.com/zollo/platform). Long-form docs are in Notion (Homelab →
Zollo Platform). Write new code in Python unless this repo is already another language.

- **Before opening a PR, run the `zollo-pr-ready` skill**: repo checks → two-axis code review
  (`mattpocock-skills:code-review`, standards + spec, against `origin/main`) plus the built-in
  bug-focused `/code-review` → fix every reasonable finding and re-commit until clean → open the
  PR with a "Review" section listing what was fixed or skipped. Copilot review is not used.
- The `claude-review` check re-runs the review on every PR and posts one comment; address its
  reasonable findings the same way.
- PR titles are Conventional Commits (squash merge; the title drives the release version).
- Dependency updates come from Renovate (`renovate.json` extends the platform preset).
- Files marked "Managed by zollo/platform tools/bootstrap" are regenerated by that script; change
  them in zollo/platform.

## Agent skills

### Issue tracker

GitHub Issues for this repo, through `gh`. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default roles (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`,
`wontfix`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` and `docs/adr/` at the repo root, created when needed. See
`docs/agents/domain.md`.
<!-- zollo-platform:end -->
