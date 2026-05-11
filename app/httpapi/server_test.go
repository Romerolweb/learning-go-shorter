package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"go-shorter/auth"
	"go-shorter/model"
	"go-shorter/store"
)

var testSecret = []byte(strings.Repeat("k", 32))

type stubGenerator struct {
	codes []string
	i     int
	mu    sync.Mutex
}

func (g *stubGenerator) Generate() (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.i >= len(g.codes) {
		return "", errors.New("stub exhausted")
	}
	c := g.codes[g.i]
	g.i++
	return c, nil
}

func newServerForTest(t *testing.T, codes ...string) (*Server, *store.GormStore) {
	t.Helper()
	conn, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	if err := model.Migrate(conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	st := store.New(conn)
	v := auth.NewVerifier(testSecret, "")
	gen := &stubGenerator{codes: codes}
	return NewServer(st, v, gen, "https://goly.example"), st
}

func bearer(t *testing.T) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "tester",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	s, err := tok.SignedString(testSecret)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return "Bearer " + s
}

func TestHealthz(t *testing.T) {
	srv, _ := newServerForTest(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestCreateRequiresAuth(t *testing.T) {
	srv, _ := newServerForTest(t)
	body, _ := json.Marshal(createRequest{Redirect: "https://example.com"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestCreateRandomCode(t *testing.T) {
	srv, st := newServerForTest(t, "abc1234")
	body, _ := json.Marshal(createRequest{Redirect: "https://example.com/very/long"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp linkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Goly != "abc1234" || !resp.Random {
		t.Errorf("response: %+v", resp)
	}
	if resp.ShortURL != "https://goly.example/abc1234" {
		t.Errorf("short_url = %q", resp.ShortURL)
	}
	if _, err := st.Get(context.Background(), "abc1234"); err != nil {
		t.Errorf("not persisted: %v", err)
	}
}

func TestCreateCustomCode(t *testing.T) {
	srv, _ := newServerForTest(t)
	body, _ := json.Marshal(createRequest{Redirect: "https://example.com", Goly: "custom"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp linkResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Goly != "custom" || resp.Random {
		t.Errorf("response: %+v", resp)
	}
}

func TestCreateRetriesOnCollision(t *testing.T) {
	srv, st := newServerForTest(t, "dup", "fresh1")
	// Pre-seed "dup" so the first generated code collides.
	if err := st.Create(context.Background(), &model.Goly{Redirect: "https://taken", Goly: "dup"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	body, _ := json.Marshal(createRequest{Redirect: "https://example.com"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp linkResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Goly != "fresh1" {
		t.Errorf("expected retry to use fresh1, got %q", resp.Goly)
	}
}

func TestCreateRejectsInvalidRedirect(t *testing.T) {
	srv, _ := newServerForTest(t)
	for _, bad := range []string{"", "not a url", "ftp://example.com", "/relative/path"} {
		body, _ := json.Marshal(createRequest{Redirect: bad})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
		req.Header.Set("Authorization", bearer(t))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("redirect=%q status=%d, want 400", bad, rec.Code)
		}
	}
}

func TestCreateRejectsMalformedJSON(t *testing.T) {
	srv, _ := newServerForTest(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", strings.NewReader("not json"))
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestCreateCustomCodeConflict(t *testing.T) {
	srv, st := newServerForTest(t)
	if err := st.Create(context.Background(), &model.Goly{Redirect: "https://a", Goly: "taken"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	body, _ := json.Marshal(createRequest{Redirect: "https://example.com", Goly: "taken"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409", rec.Code)
	}
}

func TestGetLink(t *testing.T) {
	srv, st := newServerForTest(t)
	if err := st.Create(context.Background(), &model.Goly{Redirect: "https://x", Goly: "abc"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/links/abc", nil)
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var resp linkResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Goly != "abc" {
		t.Errorf("goly = %q", resp.Goly)
	}
}

func TestGetLinkNotFound(t *testing.T) {
	srv, _ := newServerForTest(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/links/missing", nil)
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestDeleteLink(t *testing.T) {
	srv, st := newServerForTest(t)
	if err := st.Create(context.Background(), &model.Goly{Redirect: "https://x", Goly: "del"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/links/del", nil)
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d", rec.Code)
	}
	if _, err := st.Get(context.Background(), "del"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
}

func TestRedirect(t *testing.T) {
	srv, st := newServerForTest(t)
	if err := st.Create(context.Background(), &model.Goly{Redirect: "https://destination.example/path", Goly: "go"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/go", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://destination.example/path" {
		t.Errorf("Location = %q", loc)
	}
	// Click count is incremented async; give it a moment.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		got, err := st.Get(context.Background(), "go")
		if err == nil && got.Clicked == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("click count not incremented within deadline")
}

func TestRedirectNotFound(t *testing.T) {
	srv, _ := newServerForTest(t)
	req := httptest.NewRequest(http.MethodGet, "/nothere", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestCreateRejectsBadCustomCode(t *testing.T) {
	srv, _ := newServerForTest(t)
	for _, bad := range []string{
		"with/slash",
		"has space",
		"emoji-\xF0\x9F\x98\x80",
		"healthz",      // reserved
		"api",          // reserved
		"favicon.ico",  // reserved
		"",             // empty (but goly="" routes to random path, so skip)
	} {
		if bad == "" {
			continue
		}
		body, _ := json.Marshal(createRequest{Redirect: "https://example.com", Goly: bad})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
		req.Header.Set("Authorization", bearer(t))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("goly=%q status=%d, want 400 (body=%s)", bad, rec.Code, rec.Body.String())
		}
	}
}

func TestCreateRejectsOverlongCustomCode(t *testing.T) {
	srv, _ := newServerForTest(t)
	long := strings.Repeat("a", 65)
	body, _ := json.Marshal(createRequest{Redirect: "https://example.com", Goly: long})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
	req.Header.Set("Authorization", bearer(t))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestClickIncrementBoundedUnderLoad(t *testing.T) {
	srv, st := newServerForTest(t)
	if err := st.Create(context.Background(), &model.Goly{Redirect: "https://x", Goly: "go"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Stuff the semaphore so the next redirect's increment is dropped, then
	// verify the redirect itself still returns 302 (no caller-visible
	// regression).
	for i := 0; i < cap(srv.clickSlots); i++ {
		srv.clickSlots <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(srv.clickSlots); i++ {
			<-srv.clickSlots
		}
	}()

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/go", nil))
	if rec.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", rec.Code)
	}
}

func TestValidateCustomCode(t *testing.T) {
	good := []string{"a", "Ab1", "with-dash", "with_underscore", "MiX3D"}
	for _, c := range good {
		if err := validateCustomCode(c); err != nil {
			t.Errorf("validateCustomCode(%q) unexpected error: %v", c, err)
		}
	}
	bad := []string{"", "with/slash", "ws ", "emoji😀", "healthz", "api", "favicon.ico", strings.Repeat("a", 65)}
	for _, c := range bad {
		if err := validateCustomCode(c); err == nil {
			t.Errorf("validateCustomCode(%q) expected error, got nil", c)
		}
	}
}

func TestIsValidRedirect(t *testing.T) {
	good := []string{"http://a.com", "https://a.com/path?x=1", "https://sub.a.co/"}
	bad := []string{"", "/path", "ftp://a.com", "javascript:alert(1)", "not a url"}
	for _, u := range good {
		if !isValidRedirect(u) {
			t.Errorf("expected %q to be valid", u)
		}
	}
	for _, u := range bad {
		if isValidRedirect(u) {
			t.Errorf("expected %q to be invalid", u)
		}
	}
}
