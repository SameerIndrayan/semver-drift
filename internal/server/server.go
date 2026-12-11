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
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/history"
	"github.com/SameerIndrayan/semver-drift/internal/impact"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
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

	// Projects are the directories impact may load a project from, the
	// project must be one of them or inside one. empty means impact is off,
	// so a web page cannot make the server read any folder on the machine
	Projects []string

	// Usage loads a project for impact, usage.Load unless a test swaps it
	Usage func(dir string, opt usage.Options) (*usage.Result, error)

	mu      sync.Mutex // the analyzer is not safe for concurrent use
	reports map[string]*drift.Report
}

// New returns a server. Allowed origins are exact strings such as
// "https://pkg.go.dev" or prefixes ending in "*" such as
// "chrome-extension://*".
func New(d Differ, modules []sample.Module, origins []string) *Server {
	s := &Server{differ: d, modules: map[string]sample.Module{}, origins: origins, reports: map[string]*drift.Report{}, Usage: usage.Load}
	for _, m := range modules {
		s.modules[m.Module] = m
	}
	return s
}

// Handler returns the HTTP handler with all routes and middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for path, h := range s.routes() {
		mux.HandleFunc("GET "+path, h)
	}
	return s.guard(mux)
}

// routes maps every path to its handler, the contract test checks this
// list against the paths in openapi.yaml both ways
func (s *Server) routes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"/api/v1/health":         s.health,
		"/api/v1/history":        s.history,
		"/api/v1/history/stored": s.storedHistory,
		"/api/v1/diff":           s.diff,
		"/api/v1/impact":         s.impact,
		"/api/v1/openapi.yaml": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/yaml")
			w.Write(openAPI)
		},
	}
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
	if err := versions.CheckUpgrade(from, to); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error()) // checked here too since the differ is swappable
		return
	}
	if _, ok := s.modules[mod]; !ok {
		writeError(w, http.StatusNotFound, "module_not_in_sample", "module "+mod+" is not in the analysed sample")
		return
	}
	rep, err := s.report(r.Context(), mod, from, to)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// report answers a pair from memory or the store, else analyses it. it
// takes s.mu since the analyzer is not safe for concurrent use
func (s *Server) report(ctx context.Context, mod, from, to string) (*drift.Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rep, ok := s.lookup(mod, from, to); ok {
		return normalize(rep), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	rep, _, err := s.differ.Diff(ctx, mod, from, to)
	if err != nil {
		return nil, err
	}
	// An unknown verdict caused by the client going away or the time limit
	// is not cached, so a later request can retry it.
	if ctx.Err() == nil {
		s.reports[store.Key(mod, from, to)] = rep
	}
	return normalize(rep), nil
}

// normalize gives clients [] and {} instead of null, the contract says arrays and objects
func normalize(rep *drift.Report) *drift.Report {
	if rep.Changes != nil && rep.Counts != nil {
		return rep
	}
	c := *rep // a copy, the cached report stays as the analyzer made it
	if c.Changes == nil {
		c.Changes = []drift.Change{}
	}
	if c.Counts == nil {
		c.Counts = map[string]int{}
	}
	return &c
}

// storedHistory is every pair of a module with a report on disk, from
// earlier diff, history or study runs. it never analyses and works for
// modules outside the sample too
func (s *Server) storedHistory(w http.ResponseWriter, r *http.Request) {
	mod := r.URL.Query().Get("module")
	if mod == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "query parameter module is required")
		return
	}
	if s.Store == nil {
		writeError(w, http.StatusServiceUnavailable, "store_off", "the server runs without a report store (-store off)")
		return
	}
	reps, err := s.Store.List(mod)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error()) // a path the proxy would reject too
		return
	}
	tl := history.FromReports(mod, reps)
	tl.License = s.modules[mod].License // known for sample modules only, else left out
	writeJSON(w, http.StatusOK, tl)
}

// impactResponse is impact.Report plus the verdict the cli turns into exit 1
type impactResponse struct {
	*impact.Report
	Affected bool `json:"affected"`
}

// impact loads a local project, diffs the version its go.mod requires
// against to, and lists the places where a used symbol breaks, like the
// impact command
func (s *Server) impact(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dir, mod, to := q.Get("dir"), q.Get("module"), q.Get("to")
	if dir == "" || mod == "" || !semver.IsValid(to) {
		writeError(w, http.StatusBadRequest, "bad_request", "dir, module and to are required; to must be a version like v1.2.3")
		return
	}
	tests := false
	if v := q.Get("tests"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "tests must be true or false")
			return
		}
		tests = b
	}
	root, err := s.projectDir(dir)
	if err != nil {
		writeError(w, http.StatusForbidden, "project_not_allowed", err.Error())
		return
	}
	from, replace, err := impact.Required(root, mod)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if semver.Compare(to, from) <= 0 {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("go.mod requires %s %s, impact checks upgrades to a newer version only", mod, from)) // a downgrade has no semver step to judge
		return
	}
	res, err := s.Usage(root, usage.Options{Tests: tests}) // outside the lock, go list can take a while
	if err == nil && res.Module == "" {
		err = fmt.Errorf("no packages of a main module found in %s", root)
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "project_not_loaded", err.Error())
		return
	}
	d, err := s.report(r.Context(), mod, from, to)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	rep := impact.Build(res, d)
	rep.Replace = replace // the diff is of proxy releases, the local copy may differ
	writeJSON(w, http.StatusOK, impactResponse{Report: rep, Affected: rep.Affected()})
}

// projectDir resolves dir and checks it lies inside one of s.Projects,
// symlinks resolved on both sides so a link cannot point out of a root
func (s *Server) projectDir(dir string) (string, error) {
	if len(s.Projects) == 0 {
		return "", fmt.Errorf("impact is off, start serve with -projects DIR to allow projects under DIR")
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("dir must be an absolute path, got %q", dir)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("dir %s: %v", dir, err)
	}
	for _, p := range s.Projects {
		root, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, real)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return real, nil
		}
	}
	return "", fmt.Errorf("dir %s is not inside an allowed project directory", dir)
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
