// Package httpapi wires the HTTP surface of the service. The router uses
// the Go 1.22 net/http pattern syntax — no third-party router — so there's
// one less moving part to learn and audit.
//
// Routes:
//
//	GET  /healthz             liveness probe (no auth)
//	GET  /{code}              redirect to the stored URL (no auth)
//	POST /api/v1/links        create a short link (auth)
//	GET  /api/v1/links/{code} read link info (auth)
//	DELETE /api/v1/links/{code} delete a link (auth)
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"go-shorter/auth"
	"go-shorter/model"
	"go-shorter/store"
)

// CodeGenerator is the narrow interface httpapi depends on from shorten,
// so handler tests can inject deterministic codes.
type CodeGenerator interface {
	Generate() (string, error)
}

type Server struct {
	store    store.Store
	verifier *auth.Verifier
	gen      CodeGenerator
	baseURL  string

	// maxCreateRetries caps how many times we retry random-code generation
	// when the first pick collides. With a 7-char base62 alphabet, > 1
	// collision in a row is astronomically unlikely.
	maxCreateRetries int
}

func NewServer(s store.Store, v *auth.Verifier, g CodeGenerator, baseURL string) *Server {
	return &Server{
		store:            s,
		verifier:         v,
		gen:              g,
		baseURL:          baseURL,
		maxCreateRetries: 5,
	}
}

// Handler returns the configured *http.ServeMux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /{code}", s.handleRedirect)

	protected := http.NewServeMux()
	protected.HandleFunc("POST /api/v1/links", s.handleCreate)
	protected.HandleFunc("GET /api/v1/links/{code}", s.handleGet)
	protected.HandleFunc("DELETE /api/v1/links/{code}", s.handleDelete)

	mux.Handle("/api/v1/", s.verifier.Middleware(protected))
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (s *Server) handleRedirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if code == "" || code == "healthz" || code == "favicon.ico" {
		http.NotFound(w, r)
		return
	}
	g, err := s.store.Get(r.Context(), code)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// Fire-and-forget the click increment so the redirect latency isn't
	// gated on the UPDATE round-trip. We detach from the request context
	// so a client disconnect doesn't cancel the write.
	go func(code string) {
		_ = s.store.IncrementClicks(context.Background(), code)
	}(code)

	http.Redirect(w, r, g.Redirect, http.StatusFound)
}

type createRequest struct {
	Redirect string `json:"redirect"`
	Goly     string `json:"goly,omitempty"`
}

type linkResponse struct {
	Goly     string `json:"goly"`
	Redirect string `json:"redirect"`
	Clicked  uint64 `json:"clicked"`
	Random   bool   `json:"random"`
	ShortURL string `json:"short_url"`
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if !isValidRedirect(req.Redirect) {
		http.Error(w, "redirect must be an absolute http(s) URL", http.StatusBadRequest)
		return
	}

	g := &model.Goly{Redirect: req.Redirect}
	if req.Goly != "" {
		g.Goly = req.Goly
		g.Random = false
		if err := s.store.Create(r.Context(), g); err != nil {
			s.writeStoreError(w, err)
			return
		}
	} else {
		g.Random = true
		if err := s.createWithRandomCode(r.Context(), g); err != nil {
			s.writeStoreError(w, err)
			return
		}
	}

	writeJSON(w, http.StatusCreated, s.toResponse(g))
}

func (s *Server) createWithRandomCode(ctx context.Context, g *model.Goly) error {
	for attempt := 0; attempt < s.maxCreateRetries; attempt++ {
		code, err := s.gen.Generate()
		if err != nil {
			return err
		}
		g.Goly = code
		err = s.store.Create(ctx, g)
		if err == nil {
			return nil
		}
		if !errors.Is(err, store.ErrConflict) {
			return err
		}
	}
	return errors.New("exhausted retries generating a unique code")
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	g, err := s.store.Get(r.Context(), code)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toResponse(g))
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if err := s.store.Delete(r.Context(), code); err != nil {
		s.writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, store.ErrConflict):
		http.Error(w, "code already exists", http.StatusConflict)
	default:
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func (s *Server) toResponse(g *model.Goly) linkResponse {
	return linkResponse{
		Goly:     g.Goly,
		Redirect: g.Redirect,
		Clicked:  g.Clicked,
		Random:   g.Random,
		ShortURL: s.baseURL + "/" + g.Goly,
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func isValidRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}
