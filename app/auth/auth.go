// Package auth verifies HS256 JWT bearer tokens and exposes a net/http
// middleware. Verification is intentionally narrow: signature, expiry, and
// (optionally) issuer. No session storage, no key rotation logic — that's
// the job of the issuer / API gateway in front of this service.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

type ctxKey struct{}

// Verifier validates JWTs signed with HS256.
type Verifier struct {
	secret []byte
	issuer string // optional; "" disables issuer check
}

func NewVerifier(secret []byte, issuer string) *Verifier {
	return &Verifier{secret: secret, issuer: issuer}
}

// Verify parses and validates a raw token string, returning the subject
// claim. We expose only the subject because handlers don't currently need
// the full claim set — keeping the surface small avoids accidental reliance
// on attacker-controlled fields.
func (v *Verifier) Verify(raw string) (subject string, err error) {
	tok, err := jwt.Parse(raw, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return v.secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		return "", fmt.Errorf("auth: parse token: %w", err)
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok || !tok.Valid {
		return "", errors.New("auth: token invalid")
	}
	if v.issuer != "" {
		iss, _ := claims["iss"].(string)
		if iss != v.issuer {
			return "", fmt.Errorf("auth: issuer %q not allowed", iss)
		}
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return "", errors.New("auth: token missing sub claim")
	}
	return sub, nil
}

// Middleware returns an http.Handler wrapper that rejects requests whose
// Authorization header is missing or invalid. On success, the subject is
// stored on the request context.
func (v *Verifier) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := bearerToken(r.Header.Get("Authorization"))
		if err != nil {
			writeUnauthorized(w, err.Error())
			return
		}
		sub, err := v.Verify(raw)
		if err != nil {
			writeUnauthorized(w, "invalid token")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithSubject(r.Context(), sub)))
	})
}

func bearerToken(header string) (string, error) {
	if header == "" {
		return "", errors.New("missing Authorization header")
	}
	// RFC 6750 §2.1: the "Bearer" scheme name is case-insensitive.
	const prefix = "Bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", errors.New("Authorization header must use Bearer scheme")
	}
	raw := strings.TrimSpace(header[len(prefix):])
	if raw == "" {
		return "", errors.New("empty bearer token")
	}
	return raw, nil
}

func writeUnauthorized(w http.ResponseWriter, msg string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="goly"`)
	http.Error(w, msg, http.StatusUnauthorized)
}

// WithSubject stores the authenticated subject on a context. Exported so
// tests can construct a pre-authenticated request without minting a token.
func WithSubject(ctx context.Context, sub string) context.Context {
	return context.WithValue(ctx, ctxKey{}, sub)
}

// SubjectFromContext returns the subject set by Middleware, or "" if none.
func SubjectFromContext(ctx context.Context) string {
	sub, _ := ctx.Value(ctxKey{}).(string)
	return sub
}
