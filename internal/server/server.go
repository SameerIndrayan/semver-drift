// Package server is the local HTTP API that the browser extension reads.
// It binds to loopback only, checks the Host header (against DNS
// rebinding) and answers cross-origin requests only from allowed origins.
package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"golang.org/x/mod/semver"
)

//go:embed openapi.yaml
var openAPI []byte

// Differ is the part of analyze.Analyzer the server needs.
type Differ interface {
	Diff(ctx context.Context, module, old, new string) (*drift.Report, analyze.Timing, error)
}

// Server serves module histories from the sample and diffs on demand.
type Server struct {
	differ  Differ
	modules map[string]sample.Module
	origins []string // exact origins, or prefixes ending in "*"

	// Store, when set, holds reports written by earlier runs (of the
	// server, the CLI or a study). History shows them and diff answers
	// from them, so results survive a restart.
	Store *store.Store

	mu      sync.Mutex // the analyzer is not safe for concurrent use
	reports map[string]*drift.Report
}

// New returns a server. Allowed origins are exact strings such as
// "https://pkg.go.dev" or prefixes ending in "*" such as
// "chrome-extension://*".
func New(d Differ, modules []sample.Module, origins []string) *Server {
	s := &Server{differ: d, modules: map[string]sample.Module{}, origins: origins, reports: map[string]*drift.Report{}}
	for _, m := range modules {
		s.modules[m.Module] = m
	}
	return s
}

// Handler returns the HTTP handler with all routes and middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/history", s.history)
	mux.HandleFunc("GET /api/v1/diff", s.diff)
	mux.HandleFunc("GET /api/v1/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		w.Write(openAPI)
	})
	return s.guard(mux)
}

// CheckLoopback refuses listen addresses that are not loopback.
func CheckLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("refusing to listen on %q: only loopback addresses are allowed", addr)
	}
	return nil
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "host_not_allowed", "requests must use a loopback host name")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			if !s.originAllowed(origin) {
				writeError(w, http.StatusForbidden, "origin_not_allowed", "origin "+origin+" is not allowed")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) originAllowed(origin string) bool {
	for _, o := range s.origins {
		if p, ok := strings.CutSuffix(o, "*"); ok {
			if strings.HasPrefix(origin, p) && len(origin) > len(p) {
				return true
			}
		} else if origin == o {
			return true
		}
	}
	return false
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "modules": len(s.modules)})
}

// historyResponse is a module's releases with the verdict of every pair
// that has been analysed so far ("not_analysed" otherwise).
type historyResponse struct {
	Module   string           `json:"module"`
	License  string           `json:"license"`
	Releases []sample.Release `json:"releases"`
	Pairs    []pairStatus     `json:"pairs"`
}

type pairStatus struct {
	Old       string `json:"old"`
	New       string `json:"new"`
	Step      string `json:"step"`
	Status    string `json:"status"`
	Breaking  int    `json:"breaking"`
	Violation bool   `json:"violation"`
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	mod := r.URL.Query().Get("module")
	if mod == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "query parameter module is required")
		return
	}
	m, ok := s.modules[mod]
	if !ok {
		writeError(w, http.StatusNotFound, "module_not_in_sample", "module "+mod+" is not in the analysed sample")
		return
	}
	resp := historyResponse{Module: m.Module, License: m.License, Releases: m.Releases, Pairs: []pairStatus{}}
	s.mu.Lock()
	for _, p := range m.Pairs {
		ps := pairStatus{Old: p.Old, New: p.New, Step: string(p.Step), Status: "not_analysed"}
		if rep, ok := s.lookup(m.Module, p.Old, p.New); ok {
			ps.Status = string(rep.Status)
			ps.Breaking = len(rep.Breaking())
			ps.Violation = rep.Violation()
		}
		resp.Pairs = append(resp.Pairs, ps)
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) diff(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mod, from, to := q.Get("module"), q.Get("from"), q.Get("to")
	if mod == "" || !semver.IsValid(from) || !semver.IsValid(to) {
		writeError(w, http.StatusBadRequest, "bad_request", "module, from and to are required; from and to must be versions like v1.2.3")
		return
	}
	if _, ok := s.modules[mod]; !ok {
		writeError(w, http.StatusNotFound, "module_not_in_sample", "module "+mod+" is not in the analysed sample")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := store.Key(mod, from, to)
	if rep, ok := s.lookup(mod, from, to); ok {
		writeJSON(w, http.StatusOK, rep)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	rep, _, err := s.differ.Diff(ctx, mod, from, to)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	// An unknown verdict caused by the client going away or the time limit
	// is not cached, so a later request can retry it.
	if ctx.Err() == nil {
		s.reports[k] = rep
	}
	writeJSON(w, http.StatusOK, rep)
}

// lookup finds a report in memory or, failing that, in the store. A
// stored report is kept in memory afterwards. A missing or corrupt file is
// a miss; the analyzer then analyses the pair and replaces the file. The
// caller holds s.mu.
func (s *Server) lookup(mod, old, new string) (*drift.Report, bool) {
	k := store.Key(mod, old, new)
	if rep, ok := s.reports[k]; ok {
		return rep, true
	}
	if s.Store == nil {
		return nil, false
	}
	rep, err := s.Store.Get(mod, old, new)
	if err != nil {
		return nil, false
	}
	s.reports[k] = rep
	return rep, true
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]apiError{"error": {Code: code, Message: msg}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
