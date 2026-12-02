package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func get(t *testing.T, h http.Handler, path string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range header {
		req.Header[k] = v
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestMetricsByRoute(t *testing.T) {
	h := testServer().Handler()
	get(t, h, "/api/types", nil)
	get(t, h, "/healthz", nil)

	body := get(t, h, "/metrics", nil).Body.String()
	want := `http_requests_total{method="GET",route="/api/types",service="diglett",status="200"} 1`
	if !strings.Contains(body, want) {
		t.Fatalf("metrics lack %q:\n%s", want, body)
	}
	for _, quiet := range []string{`route="/healthz"`, `route="GET /metrics"`} {
		if strings.Contains(body, quiet) {
			t.Fatalf("probe or scrape counted (%s)", quiet)
		}
	}
	if !strings.Contains(body, "http_request_duration_seconds_bucket") || !strings.Contains(body, "http_requests_in_progress") {
		t.Fatal("duration or in-progress metric missing")
	}
}

func TestMetricsHiddenBehindProxy(t *testing.T) {
	h := testServer().Handler()
	for _, name := range proxyHeaders {
		rr := get(t, h, "/metrics", http.Header{name: {"203.0.113.9"}})
		if rr.Code != http.StatusNotFound {
			t.Fatalf("%s: /metrics answered %d through a proxy", name, rr.Code)
		}
	}
}

func TestRequestID(t *testing.T) {
	h := testServer().Handler()
	if id := get(t, h, "/api/version", http.Header{"X-Request-Id": {"abc-123"}}).Header().Get("X-Request-ID"); id != "abc-123" {
		t.Fatalf("incoming id not kept: %q", id)
	}
	id := get(t, h, "/api/version", http.Header{"X-Request-Id": {"bad id\n"}}).Header().Get("X-Request-ID")
	if len(id) != 32 {
		t.Fatalf("unsafe id not replaced: %q", id)
	}
}

func TestJSONLogLine(t *testing.T) {
	var buf bytes.Buffer
	l := NewLogger(&buf, slog.LevelInfo)
	l.InfoContext(context.WithValue(context.Background(), ctxKey{}, "rid"), "request", "status", 200)

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("not JSON: %q", buf.String())
	}
	for key, want := range map[string]any{
		"level": "info", "logger": "diglett", "service": "diglett",
		"message": "request", "request_id": "rid", "status": float64(200),
	} {
		if line[key] != want {
			t.Fatalf("%s = %v, want %v (%s)", key, line[key], want, buf.String())
		}
	}
	if _, ok := line["time"].(string); !ok {
		t.Fatalf("no time: %s", buf.String())
	}
}

func TestOpenAPIDocIsCurrent(t *testing.T) {
	path := filepath.Join("..", "..", "docs", "openapi.json")
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(committed, OpenAPIJSON(SpecVersion)) {
		t.Fatal("docs/openapi.json is stale: run `go run . -openapi docs/openapi.json`")
	}
}

func TestOpenAPIServedWithServerVersion(t *testing.T) {
	rr := get(t, testServer().Handler(), "/openapi.json", nil)
	var doc struct {
		Info  struct{ Title, Version string }
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		}
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Info.Title != "Diglett" || doc.Info.Version != "test" {
		t.Fatalf("info = %+v", doc.Info)
	}
	// Every operation in the document answers on the real server.
	h := testServer().Handler()
	for path, item := range doc.Paths {
		if _, ok := item["get"]; ok {
			target := path
			if path == "/api/lookup" {
				target += "?type=A" // no hostname: a 400 from the handler, no DNS traffic
			}
			if rr := get(t, h, target, nil); rr.Code == http.StatusNotFound {
				t.Fatalf("documented %s is not served", path)
			}
		}
	}
}

func TestUnknownMethodsShareOneLabel(t *testing.T) {
	h := testServer().Handler()
	for _, m := range []string{"FOO", "BAR"} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(m, "/api/types", nil))
	}
	body := get(t, h, "/metrics", nil).Body.String()
	if !strings.Contains(body, `http_requests_total{method="OTHER",route="/api/types",service="diglett",status="200"} 2`) ||
		strings.Contains(body, `method="FOO"`) {
		t.Fatalf("unknown methods not folded into OTHER:\n%s", body)
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "[2001:db8::1]:4242"
	r.Header.Add("X-Forwarded-For", "198.51.100.7, 203.0.113.5")
	if got := clientIP(r, false); got != "2001:db8::1" {
		t.Fatalf("untrusted: %q", got)
	}
	// Only the entry the proxy added counts; the caller wrote the first one.
	if got := clientIP(r, true); got != "203.0.113.5" {
		t.Fatalf("trusted: %q", got)
	}
	r.Header.Set("X-Forwarded-For", "unknown")
	if got := clientIP(r, true); got != "2001:db8::1" {
		t.Fatalf("trusted, not an IP: %q", got)
	}
	r.Header.Del("X-Forwarded-For")
	if got := clientIP(r, true); got != "2001:db8::1" {
		t.Fatalf("trusted, no header: %q", got)
	}
}
