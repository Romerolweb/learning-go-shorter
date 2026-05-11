# Goly — System Design

A small, stateless URL shortener written in Go. The whole service fits in
one head: HTTP in, Postgres out, JWT in between.

This document explains **what the service is**, **how the pieces fit
together**, **the tradeoffs behind each choice**, and **what to study next**
if you're using this repo to learn Go.

---

## 1. Goals (and explicit non-goals)

**Goals**

- Simple to read end-to-end. A new contributor should grasp every package in
  under an hour.
- Secure-by-default: no credentials in source, JWT signature + expiry
  enforced on every protected route, no information leakage on errors.
- Fast: a redirect should require one indexed DB lookup; the click counter
  update is fire-and-forget so it never blocks the redirect.
- Maintainable: layered packages with narrow interfaces; the ORM choice is
  isolated to one package; handlers don't import GORM.
- Stateless: every request is self-contained. The service can run behind an
  API gateway with N replicas and any replica can serve any request.
- Easy auth: HS256 JWT bearer tokens with a shared secret env var.

**Non-goals (on purpose)**

- No Redis, no in-memory caches, no per-process state. The DB is the source
  of truth and is cheap enough at this scale.
- No user / account management. The issuer (gateway, IdP) decides who can
  call us; we only verify the signed token.
- No rate limiting, WAF, or TLS termination. That's the gateway's job.
- No metrics / tracing wiring. Add later when it earns its keep.
- No graceful migrations / schema versioning beyond GORM AutoMigrate. Small
  schema, single table — overkill to add a migration tool now.

---

## 2. High-level architecture

```
   ┌────────────────┐   HTTPS   ┌──────────────┐  HTTP   ┌──────────┐  SQL  ┌────────────┐
   │ Client / curl  │ ───────►  │ API Gateway  │ ──────► │  goly    │ ────► │ Postgres   │
   └────────────────┘           │ (TLS, rate   │         │ (this    │       │ (single    │
                                │  limits,     │         │  service)│       │  table)    │
                                │  WAF, JWT    │         └──────────┘       └────────────┘
                                │  optional)   │              │
                                └──────────────┘              │ (no other state)
```

- TLS terminates at the gateway. The service speaks plain HTTP internally.
- The gateway *may* validate JWTs too; we re-validate regardless so the
  service is safe to expose directly during development.
- No sticky sessions: any replica can answer any request.

---

## 3. Package layout

The whole codebase lives under `app/`. Packages are flat (no `internal/`)
because the module isn't published — adding `internal/` would be
ceremony without value at this size.

```
app/
├── main.go            wire-up + signal handling + graceful shutdown
├── main_test.go
├── DESIGN.md → ../DESIGN.md   (this file lives at repo root)
├── config/            env loading; the only place that reads os.Getenv
├── model/             domain types (Goly) + DB open/migrate
├── store/             repository over GORM; exposes Store interface
├── shorten/           random base62 code generation
├── auth/              JWT HS256 verifier + http middleware
└── httpapi/           routes + handlers (no DB types leak in)
```

**Dependency direction** flows one way: `main` → `httpapi` → `{store,
auth, shorten}` → `model`. Lower layers never import higher ones, so the
graph is a DAG and packages stay testable in isolation.

```
main ──► config
     ├─► model ───► (gorm)
     ├─► store ───► model
     ├─► shorten
     ├─► auth ────► (jwt/v5)
     └─► httpapi ─► store, auth (interfaces)
```

`httpapi` depends on `store.Store` (an interface) and `httpapi.CodeGenerator`
(an interface defined where it's used). The concrete types are wired in
`main`, so handler tests use in-memory fakes without touching real I/O.

---

## 4. Request paths

### 4.1 Redirect (the hot path)

```
GET /{code}
  │
  ├─► store.Get(code)               1 indexed SELECT
  ├─► 302 Location: <redirect>      response sent immediately
  └─► go IncrementClicks(code)      fire-and-forget UPDATE clicked = clicked+1
```

Why detach the click increment? Two reasons:

1. **Latency**: the redirect response goes out without waiting for the
   counter UPDATE. A 1–2 ms savings per request matters at scale.
2. **Correctness under client disconnects**: we use `context.Background()`
   for the counter, not `r.Context()`, so a client closing the connection
   the instant after the 302 doesn't lose the click.

Tradeoff: at process kill, a few un-flushed increments can be lost. That's
fine for a click counter; it would not be fine for a money counter.

### 4.2 Create (POST /api/v1/links)

```
                      ┌── JWT middleware ──┐
POST /api/v1/links ─► │ validate Bearer    │ ─► validate JSON body
                      └────────────────────┘    validate redirect URL
                                                │
                                                ├─► custom code? store.Create (may 409)
                                                └─► random code? loop:
                                                      shorten.Generate()
                                                      store.Create
                                                      retry on ErrConflict (≤ 5)
```

We retry on conflict instead of pre-checking existence: the pre-check would
be racy (TOCTOU) and slower. The DB unique index is the source of truth.

### 4.3 Read / Delete

Straight pass-throughs to `store.Get` / `store.Delete`, mapping the two
sentinel errors (`ErrNotFound`, `ErrConflict`) to 404 / 409.

---

## 5. Data model

Single table, single struct. Defined once in `model/model.go`:

```go
type Goly struct {
    ID       uint64 `json:"id" gorm:"primaryKey"`
    Redirect string `json:"redirect"`
    Goly     string `json:"goly" gorm:"uniqueIndex;not null"`
    Clicked  uint64 `json:"clicked"`
    Random   bool   `json:"random"`
}
```

- `Goly` (the code) carries a unique index — that's how lookups stay O(log n)
  and conflicts surface deterministically.
- `Clicked` is a `uint64` and is mutated with `UPDATE … SET clicked = clicked + 1`
  (atomic on the DB side; concurrent increments don't lose updates).

For millions of links you'd want to think about:

- **Index size**: the unique index on `goly` is the working set the DB hot
  cache must hold. At 100 M rows, ~1–2 GB of index — comfortable on modern
  Postgres instances.
- **Counters as a separate table**: if click rates dominate write load
  (think: viral link), the `Clicked` UPDATE will become the bottleneck.
  Solutions in order of complexity: an LRU + flush-every-N, a per-link
  counter table partitioned by hash, or an external counter service. Not
  needed yet.

---

## 6. Statelessness

The service holds no per-user / per-session state in memory:

- JWTs are self-contained (signature + claims); we don't store sessions.
- The DB connection pool is internal to a process but isn't shared state
  with clients — any replica handles any request.
- The random-code retry loop is in-request only.
- Clicks are async but isolated: each goroutine takes `code` by value and
  detaches its context.

What this buys you:

- Horizontal scale: `kubectl scale deploy/goly --replicas=N`, done.
- No sticky sessions at the gateway.
- Rolling deploys never lose state.

---

## 7. Auth (JWT HS256)

A single env var, `JWT_SECRET` (≥ 32 bytes), signs every token. The verifier
checks:

1. The signing method is HMAC (rejects `alg: none` and asymmetric algs).
2. The signature is valid against our secret.
3. The token is not expired (`exp` claim).
4. If `JWT_ISSUER` is set, the `iss` claim matches.
5. A `sub` claim is present (it's the only claim we expose to handlers via
   the request context, so leakage of attacker-controlled claims into
   business logic is structurally prevented).

Why HS256 and not RS256 here:

- Simplest possible setup: one secret, no key fetching, no JWKS rotation
  story to learn first.
- The gateway and the service share a secret out-of-band (env / secret
  manager). If you have a public issuer (Auth0, Cognito, Keycloak), swap
  `NewVerifier` for an RS256/JWKS implementation — the rest of the code
  doesn't change because the `Verify` and `Middleware` API stays the same.

What we deliberately don't do:

- No refresh tokens. The issuer owns lifetime.
- No revocation list. Short token TTLs (e.g. 15 minutes) are the lever.
- No reading custom claims (roles, scopes) yet — add when you have a real
  authorization story, not before.

---

## 8. Security posture

- **No secrets in source.** Both creds and the JWT secret come from env
  vars; `config.Load` reports *every* missing var at once.
- **Open-redirect prevention.** `isValidRedirect` requires an absolute
  `http(s)` URL with a host. Schemes like `javascript:` and `ftp://` and
  relative paths are rejected at the handler boundary.
- **Body size limit.** `http.MaxBytesReader` caps POST bodies at 4 KiB.
- **Slow-loris mitigation.** `http.Server.ReadHeaderTimeout` is set; a
  client can't tie up a goroutine by trickling header bytes.
- **No detailed error leakage.** Handlers return `"internal error"` /
  `"not found"` / `"invalid JSON body"` — never raw driver messages.
- **JWT alg pinning.** `jwt.WithValidMethods([]string{"HS256"})` blocks
  the classic alg-confusion attack.
- **Known follow-ups.**
  - Rotate the historical Postgres password (still present in commits
    `872bc9e` / `3252405`). The refactor stops new leakage but doesn't
    redact history.
  - Add a structured logger that omits headers / bodies by default.
  - Add rate limiting at the gateway (per-IP and per-subject).

---

## 9. Performance budget

A back-of-the-envelope for *millions of users*:

| Operation | Cost | Notes |
| --- | --- | --- |
| `GET /{code}` redirect | 1 indexed SELECT + async UPDATE | The hot path. Tens of thousands per second per replica on commodity Postgres. |
| `POST /api/v1/links` (custom) | 1 INSERT | Bounded by client write rate. |
| `POST /api/v1/links` (random) | 1–2 INSERTs (retry on collision) | Collision at 7 chars is < 1 in 10⁹ at 10 M rows. |
| `GET /api/v1/links/{code}` | 1 indexed SELECT | Auth + Postgres. |
| `DELETE /api/v1/links/{code}` | 1 DELETE | Auth + Postgres. |

When to graduate from this design:

- **> a few thousand redirects per second per replica**: introduce an
  in-memory LRU for `(code → redirect)` reads on each replica. The DB
  still owns truth; the cache is best-effort.
- **Hot single keys**: write-batch click increments via a buffered channel,
  flushing every N or every T.
- **> 100 M rows**: consider partitioning the `golies` table by hash of
  `goly` to keep individual index leaves small.

---

## 10. Testing strategy

- **Unit tests per package** using in-memory SQLite (via `gorm.io/driver/sqlite`)
  for store/model. No Postgres needed in CI.
- **Handler tests** use `httptest` and a real `*GormStore` over SQLite so
  the wiring is exercised end-to-end without mocks.
- **JWT tests** mint tokens with the same secret to exercise the happy path,
  expiry, wrong secret, `alg: none`, issuer mismatch, missing `sub`.
- **Race tests** are on (`go test -race`) in CI to catch regressions in the
  fire-and-forget click goroutine.

CI runs `go vet`, `go build`, and `go test ./... -race -cover` on push
to main and on PRs (`.github/workflows/ci.yml`).

---

## 11. Operating it

### Required env vars

| Var | Purpose | Example |
| --- | --- | --- |
| `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE` | Postgres connection | `db.internal`, `5432`, `goly`, `…`, `goly` |
| `PGSSLMODE` (optional) | Postgres TLS mode | `require` in prod |
| `JWT_SECRET` | HS256 signing key (≥ 32 bytes) | random 32+ bytes |
| `JWT_ISSUER` (optional) | Asserted against `iss` claim | `https://goly-issuer.example` |
| `LISTEN_ADDR` (optional) | HTTP listen address | `:8080` |
| `BASE_URL` (optional) | Used in `short_url` responses | `https://goly.example` |

### Deploying behind an API gateway

- The gateway terminates TLS, applies rate limiting and WAF rules, and
  forwards requests to the service over plain HTTP.
- If the gateway also validates JWTs, that's redundant defense-in-depth —
  the service still verifies independently.
- Use the gateway to route only `/api/v1/links*` to authenticated paths if
  you want, but the service already enforces auth on those routes itself.

### Graceful shutdown

`main.run` listens for SIGINT / SIGTERM, calls `http.Server.Shutdown` with
`Config.ShutdownTimeout` (default 15 s), and propagates any listen error.
That's enough for rolling deploys: in-flight requests drain, then the
process exits cleanly.

---

## 12. Is this a good Go-learning project?

**Yes — short answer.** A URL shortener hits most of the muscles you want
to build:

- `net/http` (1.22 routing patterns), `httptest`, middleware composition.
- `context.Context` propagation, including the subtle case where you
  deliberately *don't* propagate (fire-and-forget click).
- `encoding/json`, struct tags, JSON contract testing.
- Database access via GORM — and the *cost* of an ORM (you'll see why
  the `store` package wraps it behind an interface).
- Error wrapping (`fmt.Errorf(... %w ...)`) and sentinel errors
  (`store.ErrNotFound`).
- Goroutines + race detector (the click goroutine).
- Crypto: `crypto/rand` + rejection sampling to avoid modulo bias.
- JWTs: signature schemes, claim validation, the `alg: none` footgun.
- Config from env, graceful shutdown via `signal.NotifyContext`.

**Things this project deliberately leaves for you to add as exercises.**

1. Swap GORM for `database/sql` + `pgx` directly. You'll appreciate the
   `Store` interface — only `store.go` changes.
2. Add metrics with `expvar` or Prometheus. The first counter you'll want
   is "redirect by code → not_found".
3. Add structured logging (`log/slog` is in the standard library now) and
   thread a request ID through the context.
4. Add an LRU cache in front of `store.Get` and benchmark redirect latency
   before / after with `go test -bench`.
5. Replace HS256 with RS256 + JWKS. The `auth.Verifier` interface won't
   need to change at the call sites.
6. Add a `users` table and per-subject authorization (only the creator can
   delete a link). This is where the `sub` claim from the JWT pays off.
7. Add a benchmark for `shorten.Generate` and convince yourself the
   rejection-sampling loop terminates in expected time.

**Where I'd be careful as a learner.**

- Don't take this layout as a universal pattern. The "flat packages, no
  `internal/`" choice fits *this size*. A larger service will want
  `internal/`, sub-binaries under `cmd/`, and more rigorous dependency
  rules.
- GORM hides a lot. Read the SQL it generates (`db.Debug()`) at least
  once to demystify it.
- "Stateless" is a property of the service, not of the system. Postgres is
  state; the DB connection pool inside each replica is local state with a
  lifetime; goroutines launched for clicks are state. The win is that
  *clients* don't pin to a replica.

---

## 13. Future work

- Replace `error.log` file fallback with structured logging.
- Add OpenAPI spec generation for the `/api/v1` surface.
- Move from `gorm.AutoMigrate` to versioned SQL migrations once the schema
  has more than one table.
- Add a `cmd/migrate` and a `cmd/server` split when there's a real reason
  for two binaries (today there isn't).
- Add an integration test that boots a real Postgres via `testcontainers-go`.
