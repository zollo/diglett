package server

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"

	"github.com/zollo/diglett/internal/lookup"
)

// The OpenAPI document is generated from this route table and the Go response
// types, and the same table registers the API routes, so the spec can't miss one.
// docs/openapi.json is the committed copy (`go run . -openapi docs/openapi.json`);
// TestOpenAPIDocIsCurrent fails when it is stale.

// SpecVersion is the info.version of the committed docs/openapi.json.
const SpecVersion = "1.0.0"

type param struct {
	Name, Type, Description string
	Array                   bool
}

type operation struct {
	Method      string
	OperationID string
	Summary     string
	Description string
	Query       []param
	Body        any // request body type (JSON), nil for none
	Response    any // 200 response type
	TextPlain   bool
}

type apiRoute struct {
	Path       string
	Operations []operation
	handler    func(*Server) http.HandlerFunc
}

type versionResponse struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type typesResponse struct {
	Types []string `json:"types" desc:"Record types the lookup endpoint accepts (besides AUTO)."`
}

type healthResponse struct {
	Status string `json:"status"`
}

type errorResponse struct {
	Error string `json:"error"`
}

var lookupQuery = []param{
	{Name: "name", Type: "string", Array: true, Description: "Hostname(s) to look up; repeatable or comma/newline separated. Aliases: host, hostname, q."},
	{Name: "type", Type: "string", Description: "Record type (A, AAAA, MX, ...). Empty or AUTO discovers the common types."},
	{Name: "resolver", Type: "string", Array: true, Description: "Resolver id(s) from /api/resolvers (or addresses, when custom resolvers are allowed); repeatable or comma separated. Alias: resolvers. Empty uses the defaults."},
	{Name: "reverse", Type: "boolean", Description: "Reverse (PTR) lookup: each name is an IP address."},
	{Name: "trace", Type: "boolean", Description: "Trace the delegation from the root servers, like dig +trace."},
	{Name: "dnssec", Type: "boolean", Description: "Set the DO bit and return DNSSEC records."},
	{Name: "text", Type: "boolean", Description: "Return dig-style plain text instead of JSON (or send Accept: text/plain)."},
}

var apiRoutes = []apiRoute{
	{
		Path: "/api/lookup",
		Operations: []operation{
			{
				Method: http.MethodGet, OperationID: "lookup_get", Summary: "Look up DNS records (query parameters)",
				Description: "Queries every hostname against every resolver and returns the answers side by side.",
				Query:       lookupQuery, Response: lookup.Response{}, TextPlain: true,
			},
			{
				Method: http.MethodPost, OperationID: "lookup", Summary: "Look up DNS records",
				Description: "Queries every hostname against every resolver and returns the answers side by side.",
				Query:       lookupQuery[len(lookupQuery)-1:], Body: lookup.Request{}, Response: lookup.Response{}, TextPlain: true,
			},
		},
		handler: func(s *Server) http.HandlerFunc { return s.handleLookup },
	},
	{
		Path: "/api/resolvers",
		Operations: []operation{{
			Method: http.MethodGet, OperationID: "list_resolvers", Summary: "List the configured resolvers",
			Description: "The resolvers lookups can use, the default selection and the supported record types.",
			Response:    resolversResponse{},
		}},
		handler: func(s *Server) http.HandlerFunc { return s.handleResolvers },
	},
	{
		Path: "/api/types",
		Operations: []operation{{
			Method: http.MethodGet, OperationID: "list_types", Summary: "List the supported record types",
			Response: typesResponse{},
		}},
		handler: func(s *Server) http.HandlerFunc { return s.handleTypes },
	},
	{
		Path: "/api/version",
		Operations: []operation{{
			Method: http.MethodGet, OperationID: "version", Summary: "Server version",
			Response: versionResponse{},
		}},
		handler: func(s *Server) http.HandlerFunc { return s.handleVersion },
	},
	{
		Path: "/healthz",
		Operations: []operation{{
			Method: http.MethodGet, OperationID: "health", Summary: "Liveness probe",
			Response: healthResponse{},
		}},
		handler: func(s *Server) http.HandlerFunc { return s.handleHealth },
	},
}

// OpenAPI builds the OpenAPI 3.1 document for the given server version.
func OpenAPI(version string) map[string]any {
	g := &schemaGen{schemas: map[string]any{}}
	errRef := g.ref(reflect.TypeOf(errorResponse{}))
	paths := map[string]any{}
	for _, rt := range apiRoutes {
		item := map[string]any{}
		for _, op := range rt.Operations {
			content := map[string]any{"application/json": map[string]any{"schema": g.ref(reflect.TypeOf(op.Response))}}
			if op.TextPlain {
				content["text/plain"] = map[string]any{"schema": map[string]any{"type": "string", "description": "One dig-style block per query."}}
			}
			responses := map[string]any{"200": map[string]any{"description": "OK", "content": content}}
			if op.Body != nil || len(op.Query) > 0 {
				responses["400"] = map[string]any{
					"description": "Invalid request: malformed JSON body, no hostname, too many hostnames or resolvers, an unknown resolver or record type.",
					"content":     map[string]any{"application/json": map[string]any{"schema": errRef}},
				}
				responses["405"] = map[string]any{
					"description": "Method not allowed.",
					"content":     map[string]any{"application/json": map[string]any{"schema": errRef}},
				}
			}
			o := map[string]any{
				"operationId": op.OperationID,
				"summary":     op.Summary,
				"responses":   responses,
			}
			if op.Description != "" {
				o["description"] = op.Description
			}
			if len(op.Query) > 0 {
				var params []any
				for _, p := range op.Query {
					schema := map[string]any{"type": p.Type}
					if p.Array {
						schema = map[string]any{"type": "array", "items": map[string]any{"type": p.Type}}
					}
					params = append(params, map[string]any{
						"name": p.Name, "in": "query", "required": false,
						"description": p.Description, "schema": schema,
					})
				}
				o["parameters"] = params
			}
			if op.Body != nil {
				o["requestBody"] = map[string]any{
					"required": true,
					"content":  map[string]any{"application/json": map[string]any{"schema": g.ref(reflect.TypeOf(op.Body))}},
				}
			}
			item[strings.ToLower(op.Method)] = o
		}
		paths[rt.Path] = item
	}
	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Diglett",
			"version":     version,
			"description": "DNS lookups across many hostnames, record types and public resolvers, with answers side by side. Public and unauthenticated.",
		},
		"paths":      paths,
		"components": map[string]any{"schemas": g.schemas},
	}
}

// OpenAPIJSON renders OpenAPI(version) as indented JSON with a trailing newline.
func OpenAPIJSON(version string) []byte {
	b, err := json.MarshalIndent(OpenAPI(version), "", "  ")
	if err != nil {
		panic(err) // only maps, slices and strings: cannot fail
	}
	return append(b, '\n')
}

// schemaGen turns Go types into JSON Schema, named structs into components.
type schemaGen struct{ schemas map[string]any }

func (g *schemaGen) ref(t reflect.Type) map[string]any {
	if t.Kind() == reflect.Struct {
		name := schemaName(t)
		if _, ok := g.schemas[name]; !ok {
			g.schemas[name] = nil // reserve: recursive types
			g.schemas[name] = g.object(t)
		}
		return map[string]any{"$ref": "#/components/schemas/" + name}
	}
	return g.schema(t)
}

func schemaName(t reflect.Type) string {
	n := t.Name()
	return strings.ToUpper(n[:1]) + n[1:]
}

func (g *schemaGen) schema(t reflect.Type) map[string]any {
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice:
		return map[string]any{"type": "array", "items": g.ref(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": g.ref(t.Elem())}
	case reflect.Struct:
		return g.ref(t)
	}
	panic("openapi: unsupported type " + t.String())
}

func (g *schemaGen) object(t reflect.Type) map[string]any {
	props := map[string]any{}
	var required []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		s := g.schema(f.Type)
		if d := f.Tag.Get("desc"); d != "" {
			if _, isRef := s["$ref"]; isRef {
				s = map[string]any{"allOf": []any{s}, "description": d}
			} else {
				s["description"] = d
			}
		}
		props[name] = s
		if !strings.Contains(opts, "omitempty") && f.Tag.Get("openapi") != "optional" {
			required = append(required, name)
		}
	}
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(OpenAPIJSON(s.version))
}
