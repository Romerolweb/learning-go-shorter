package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var testSecret = []byte(strings.Repeat("k", 32))

func mint(t *testing.T, secret []byte, claims jwt.MapClaims, method jwt.SigningMethod) string {
	t.Helper()
	tok := jwt.NewWithClaims(method, claims)
	s, err := tok.SignedString(secret)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func TestVerifyHappyPath(t *testing.T) {
	v := NewVerifier(testSecret, "")
	tok := mint(t, testSecret, jwt.MapClaims{
		"sub": "user-123",
		"exp": time.Now().Add(time.Hour).Unix(),
	}, jwt.SigningMethodHS256)

	sub, err := v.Verify(tok)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if sub != "user-123" {
		t.Errorf("sub = %q", sub)
	}
}

func TestVerifyRejectsExpired(t *testing.T) {
	v := NewVerifier(testSecret, "")
	tok := mint(t, testSecret, jwt.MapClaims{
		"sub": "u",
		"exp": time.Now().Add(-time.Hour).Unix(),
	}, jwt.SigningMethodHS256)

	if _, err := v.Verify(tok); err == nil {
		t.Fatal("expected error for expired token")
	}
}

func TestVerifyRejectsWrongSecret(t *testing.T) {
	v := NewVerifier(testSecret, "")
	other := []byte(strings.Repeat("x", 32))
	tok := mint(t, other, jwt.MapClaims{"sub": "u"}, jwt.SigningMethodHS256)

	if _, err := v.Verify(tok); err == nil {
		t.Fatal("expected error for wrong-key signature")
	}
}

func TestVerifyRejectsNoneAlg(t *testing.T) {
	v := NewVerifier(testSecret, "")
	// alg=none: try to sneak past signature check.
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": "u"})
	raw, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none: %v", err)
	}
	if _, err := v.Verify(raw); err == nil {
		t.Fatal("expected error for alg=none")
	}
}

func TestVerifyIssuerMismatch(t *testing.T) {
	v := NewVerifier(testSecret, "issuer.example")
	tok := mint(t, testSecret, jwt.MapClaims{
		"sub": "u",
		"iss": "evil.example",
		"exp": time.Now().Add(time.Hour).Unix(),
	}, jwt.SigningMethodHS256)

	if _, err := v.Verify(tok); err == nil {
		t.Fatal("expected issuer-mismatch error")
	}
}

func TestVerifyMissingSubject(t *testing.T) {
	v := NewVerifier(testSecret, "")
	tok := mint(t, testSecret, jwt.MapClaims{
		"exp": time.Now().Add(time.Hour).Unix(),
	}, jwt.SigningMethodHS256)
	if _, err := v.Verify(tok); err == nil {
		t.Fatal("expected missing-sub error")
	}
}

func TestMiddlewareAllowsValid(t *testing.T) {
	v := NewVerifier(testSecret, "")
	var seenSub string
	h := v.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenSub = SubjectFromContext(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))

	tok := mint(t, testSecret, jwt.MapClaims{
		"sub": "user-7",
		"exp": time.Now().Add(time.Hour).Unix(),
	}, jwt.SigningMethodHS256)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d", rec.Code)
	}
	if seenSub != "user-7" {
		t.Errorf("sub in context = %q", seenSub)
	}
}

func TestMiddlewareRejectsMissingHeader(t *testing.T) {
	v := NewVerifier(testSecret, "")
	h := v.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("inner handler should not run")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d", rec.Code)
	}
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Error("expected WWW-Authenticate header on 401")
	}
}

func TestMiddlewareAcceptsLowercaseBearer(t *testing.T) {
	v := NewVerifier(testSecret, "")
	h := v.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	tok := mint(t, testSecret, jwt.MapClaims{
		"sub": "u",
		"exp": time.Now().Add(time.Hour).Unix(),
	}, jwt.SigningMethodHS256)

	for _, scheme := range []string{"Bearer ", "bearer ", "BEARER ", "BeArEr "} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", scheme+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Errorf("scheme %q: status = %d, want 204", scheme, rec.Code)
		}
	}
}

func TestMiddlewareRejectsBadScheme(t *testing.T) {
	v := NewVerifier(testSecret, "")
	h := v.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Basic foo")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestSubjectFromContextEmpty(t *testing.T) {
	if got := SubjectFromContext(context.Background()); got != "" {
		t.Errorf("want empty, got %q", got)
	}
}
