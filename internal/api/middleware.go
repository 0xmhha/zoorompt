package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/backup"
	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/publish"
	"github.com/0xmhha/zoorompt/internal/review"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
	zsync "github.com/0xmhha/zoorompt/internal/sync"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

const (
	sessionCookieName  = "zoorompt_sid"
	defaultJSONBodyMax = 8 << 20  // 8 MiB
	importBodyMax      = 50 << 20 // 50 MiB
)

type ctxKey int

const (
	ctxKeyRequestID ctxKey = iota + 1
	ctxKeyAuthKind
	ctxKeyCSPNonce
)

type authKind int

const (
	authNone authKind = iota
	authBearer
	authCookie
)

func requestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID).(string); ok && v != "" {
		return v
	}
	return store.NewULID()
}

func cspNonceFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyCSPNonce).(string); ok {
		return v
	}
	return ""
}

func authKindFromContext(ctx context.Context) authKind {
	if v, ok := ctx.Value(ctxKeyAuthKind).(authKind); ok {
		return v
	}
	return authNone
}

// generateCSPNonce creates a fresh cryptographic 128-bit base64 nonce for per-request CSP style-src (N-03, N-10).
func generateCSPNonce() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		// Fall back to ULID entropy if crypto/rand ever errors (unreachable on modern OSes).
		return base64.StdEncoding.EncodeToString([]byte(store.NewULID()[:16]))
	}
	return base64.StdEncoding.EncodeToString(buf[:])
}

// buildDefaultCSP returns the strict local-only Content-Security-Policy header with per-request style nonce (N-03, N-10, RT-03).
func buildDefaultCSP(port int, nonce string) string {
	styleSrc := "'self'"
	if nonce != "" {
		styleSrc = fmt.Sprintf("'self' 'nonce-%s'", nonce)
	}
	return fmt.Sprintf(
		"default-src 'self'; script-src 'self'; style-src %s; img-src 'self' data:; font-src 'self'; connect-src 'self' ws://127.0.0.1:%d; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
		styleSrc,
		port,
	)
}

// applySecurityHeaders attaches mandatory security headers on every HTTP response with ZERO CORS headers (N-03, N-10).
func applySecurityHeaders(w http.ResponseWriter, port int, nonce string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", buildDefaultCSP(port, nonce))
	// Guarantee zero CORS headers can ever be emitted.
	h.Del("Access-Control-Allow-Origin")
	h.Del("Access-Control-Allow-Credentials")
	h.Del("Access-Control-Allow-Headers")
	h.Del("Access-Control-Allow-Methods")
	h.Del("Access-Control-Expose-Headers")
}

// slidingWindowLimiter implements a simple per-window brute-force limiter for POST /api/auth/exchange (RT-01).
type slidingWindowLimiter struct {
	mu      sync.Mutex
	maxFail int
	window  time.Duration
	clock   func() time.Time
	hits    []time.Time
}

func newSlidingWindowLimiter(maxFail int, window time.Duration, clock func() time.Time) *slidingWindowLimiter {
	if maxFail <= 0 {
		maxFail = 10
	}
	if window <= 0 {
		window = time.Minute
	}
	if clock == nil {
		clock = time.Now
	}
	return &slidingWindowLimiter{
		maxFail: maxFail,
		window:  window,
		clock:   clock,
	}
}

func (l *slidingWindowLimiter) pruneLocked(now time.Time) {
	cutoff := now.Add(-l.window)
	idx := 0
	for idx < len(l.hits) && !l.hits[idx].After(cutoff) {
		idx++
	}
	if idx > 0 {
		l.hits = append(l.hits[:0], l.hits[idx:]...)
	}
}

func (l *slidingWindowLimiter) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(l.clock())
	return len(l.hits) < l.maxFail
}

func (l *slidingWindowLimiter) RecordFailure() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	l.pruneLocked(now)
	l.hits = append(l.hits, now)
}

func (l *slidingWindowLimiter) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits = l.hits[:0]
}

// wrapSecurityMiddleware builds the strict fail-closed middleware chain (03-protocols-and-dataflow.md §2, M-10, RT-01..RT-03).
func (s *Server) wrapSecurityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Request ID + per-request cryptographic 128-bit CSP nonce + Mandatory Security Headers on EVERY response (including 401/403/429).
		reqID := store.NewULID()
		cspNonce := generateCSPNonce()
		ctx := context.WithValue(r.Context(), ctxKeyRequestID, reqID)
		ctx = context.WithValue(ctx, ctxKeyCSPNonce, cspNonce)
		r = r.WithContext(ctx)

		port := s.Port()
		expectedHost := fmt.Sprintf("127.0.0.1:%d", port)
		expectedOrigin := "http://" + expectedHost
		applySecurityHeaders(w, port, cspNonce)

		// 2. Host & Origin validation (DNS rebinding & cross-origin defense, RT-02).
		if r.Host != expectedHost {
			writeError(w, r, http.StatusForbidden, CodeForbiddenHost, "request Host header does not match 127.0.0.1 server binding", map[string]any{
				"receivedHost": r.Host,
			})
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != expectedOrigin {
			writeError(w, r, http.StatusForbidden, CodeForbiddenOrigin, "request Origin header is forbidden", map[string]any{
				"receivedOrigin": origin,
			})
			return
		}

		// 3. Auth & Fetch-Site ordering (M-10):
		// Identify valid Authorization: Bearer <token> BEFORE Sec-Fetch-Site checks so
		// non-browser CLI/Electron callers omitting Sec-Fetch-Site work cleanly.
		token := s.SessionToken()
		kind := authNone

		if authHeader := r.Header.Get("Authorization"); authHeader != "" {
			const prefix = "Bearer "
			if !strings.HasPrefix(authHeader, prefix) {
				writeError(w, r, http.StatusUnauthorized, CodeAuthTokenInvalid, "invalid Authorization header scheme", nil)
				return
			}
			presented := strings.TrimPrefix(authHeader, prefix)
			if !constantTimeEqual(presented, token) {
				writeError(w, r, http.StatusUnauthorized, CodeAuthTokenInvalid, "invalid Bearer session token", nil)
				return
			}
			kind = authBearer
		}

		if kind != authBearer {
			// Browser / non-Bearer path: enforce Sec-Fetch-Site CSRF guards (RT-02).
			fetchSite := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
			if fetchSite == "cross-site" {
				writeError(w, r, http.StatusForbidden, CodeForbiddenFetchSite, "cross-site requests are forbidden", map[string]any{
					"secFetchSite": fetchSite,
				})
				return
			}
			if isMutatingMethod(r.Method) && fetchSite != "same-origin" {
				writeError(w, r, http.StatusForbidden, CodeForbiddenFetchSite, "state-changing browser requests require Sec-Fetch-Site: same-origin", map[string]any{
					"secFetchSite": fetchSite,
				})
				return
			}

			// Inspect HttpOnly session cookie if present.
			cookieVal := ""
			hasCookie := false
			if c, err := r.Cookie(sessionCookieName); err == nil {
				hasCookie = true
				cookieVal = c.Value
			}

			// On /ws: if browser cookie is used without Bearer, require exact Origin header.
			if r.URL.Path == "/ws" {
				if hasCookie && r.Header.Get("Origin") != expectedOrigin {
					writeError(w, r, http.StatusForbidden, CodeForbiddenOrigin, "WebSocket browser session requires exact Origin header", nil)
					return
				}
				// /ws defers authentication to the 2,000 ms WS auth ticket frame (close 4401).
			} else if isPublicRoute(r.Method, r.URL.Path) {
				// Static embedded UI assets and POST /api/auth/exchange are allowed unauthenticated.
			} else {
				// All other /api/* routes require valid zoorompt_sid cookie.
				if !hasCookie {
					writeError(w, r, http.StatusUnauthorized, CodeAuthRequired, "authentication required", nil)
					return
				}
				if !constantTimeEqual(cookieVal, token) {
					writeError(w, r, http.StatusUnauthorized, CodeAuthTokenInvalid, "invalid session cookie", nil)
					return
				}
				kind = authCookie
			}
		}

		r = r.WithContext(context.WithValue(r.Context(), ctxKeyAuthKind, kind))

		// 4. Request body size limit (8 MiB default, 50 MiB on version import/save).
		if r.Body != nil && r.URL.Path != "/ws" {
			limit := int64(defaultJSONBodyMax)
			if strings.HasSuffix(r.URL.Path, "/versions/import") || strings.HasSuffix(r.URL.Path, "/versions") {
				limit = importBodyMax
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}

		next.ServeHTTP(w, r)
	})
}

func constantTimeEqual(a, b string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isPublicRoute(method, path string) bool {
	if method == http.MethodPost && path == "/api/auth/exchange" {
		return true
	}
	if (method == http.MethodGet || method == http.MethodHead) && !strings.HasPrefix(path, "/api/") && path != "/ws" {
		return true
	}
	return false
}

// ============================================================================
// JSON Response, Error Envelope & Domain Error Mapping Helpers
// ============================================================================

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, details map[string]any) {
	env := ErrorEnvelope{
		Error: ErrorDetailDTO{
			Code:      code,
			Message:   message,
			Details:   details,
			RequestID: requestIDFromContext(r.Context()),
		},
	}
	writeJSON(w, status, env)
}

func decodeJSON(r *http.Request, dst any, allowEmpty bool) error {
	if r.Body == nil {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is empty")
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is empty")
	}
	if err := json.Unmarshal([]byte(trimmed), dst); err != nil {
		return err
	}
	return nil
}

// mapDomainError converts internal domain/security sentinel errors into exact HTTP status + ErrorCode envelopes.
func mapDomainError(w http.ResponseWriter, r *http.Request, err error, extraDetails ...map[string]any) {
	if err == nil {
		return
	}
	var details map[string]any
	if len(extraDetails) > 0 && extraDetails[0] != nil {
		details = extraDetails[0]
	}

	switch {
	// 409 Conflict gates
	case errors.Is(err, diff.ErrClassElevationConfirmRequired):
		writeError(w, r, http.StatusConflict, CodeClassElevationConfirmReq, err.Error(), details)
	case errors.Is(err, engine.ErrAPIKeyRequiredForControlled), errors.Is(err, runners.ErrAPIKeyRequiredForControlled):
		writeError(w, r, http.StatusConflict, CodeAPIKeyRequiredForControlled, err.Error(), details)
	case errors.Is(err, engine.ErrCostCapExceeded):
		writeError(w, r, http.StatusConflict, CodeCostCapPaused, err.Error(), details)
	case errors.Is(err, engine.ErrExperimentAlreadyRunning), errors.Is(err, engine.ErrExperimentNotPaused), errors.Is(err, engine.ErrCostCapNotIncreased):
		writeError(w, r, http.StatusConflict, CodeValidationError, err.Error(), details)

	// 403 Forbidden security / egress / integrity gates
	case errors.Is(err, zsync.ErrRLSDisabled):
		writeError(w, r, http.StatusForbidden, CodeRLSDisabled, err.Error(), details)
	case errors.Is(err, egress.ErrShareableOnlyRequired):
		writeError(w, r, http.StatusForbidden, CodeShareableOnlyRequired, err.Error(), details)
	case errors.Is(err, egress.ErrRedactionFailed), errors.Is(err, plugins.ErrRedactionFailed), errors.Is(err, zsync.ErrRedactionFailed):
		writeError(w, r, http.StatusForbidden, CodeRedactionFailed, err.Error(), details)
	case errors.Is(err, egress.ErrSecretDetected):
		writeError(w, r, http.StatusForbidden, CodeSecretDetected, err.Error(), details)
	case errors.Is(err, egress.ErrConsentRequired):
		writeError(w, r, http.StatusForbidden, CodeConsentRequired, err.Error(), details)
	case errors.Is(err, egress.ErrNonLoopbackAddress), errors.Is(err, egress.ErrRedirectRefused):
		writeError(w, r, http.StatusForbidden, CodeLoopbackBypassDenied, err.Error(), details)
	case errors.Is(err, egress.ErrEgressDenied):
		writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), details)
	case errors.Is(err, plugins.ErrIntegrityCheckFailed), errors.Is(err, plugins.ErrPluginRevoked), errors.Is(err, plugins.ErrPluginQuarantined):
		writeError(w, r, http.StatusForbidden, CodePluginIntegrityFailed, err.Error(), details)
	case errors.Is(err, plugins.ErrInstallBlocked), errors.Is(err, plugins.ErrPermissionDenied), errors.Is(err, plugins.ErrUpgradeReapprovalRequired),
		errors.Is(err, publish.ErrForcePushForbidden), errors.Is(err, publish.ErrDefaultBranchPushForbidden),
		errors.Is(err, publish.ErrPublishApprovalRequired), errors.Is(err, publish.ErrSlotContaminationRefused),
		errors.Is(err, analyse.ErrSecurityScanFlagged):
		writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), details)

	// 404 Not Found
	case errors.Is(err, store.ErrNotFound), errors.Is(err, engine.ErrExperimentNotFound),
		errors.Is(err, osx.ErrSecretNotFound), errors.Is(err, tutorial.ErrWorkshopNotFound),
		errors.Is(err, tutorial.ErrStepNotFound), errors.Is(err, runners.ErrRunnerNotFound),
		errors.Is(err, backup.ErrIdentityNotFound):
		writeError(w, r, http.StatusNotFound, CodeNotFound, err.Error(), details)

	// 400 Bad Request / Validation / Containment
	case errors.Is(err, engine.ErrCriteriaRequired):
		writeError(w, r, http.StatusBadRequest, CodeCriteriaRequired, err.Error(), details)
	case errors.Is(err, osx.ErrPrivatePathRefused), errors.Is(err, backup.ErrPrivatePathInArchive):
		writeError(w, r, http.StatusBadRequest, CodePrivatePathRefused, err.Error(), details)
	case errors.Is(err, plugins.ErrUnpinnedGitURL), errors.Is(err, tutorial.ErrUnpinnedGitURL):
		writeError(w, r, http.StatusBadRequest, CodeUnpinnedGitURL, err.Error(), details)
	case errors.Is(err, osx.ErrPathTraversal), errors.Is(err, backup.ErrTarSlip),
		errors.Is(err, diff.ErrInvalidManifest), errors.Is(err, diff.ErrInvalidKind),
		errors.Is(err, diff.ErrInvalidOriginKind), errors.Is(err, diff.ErrEmptyImport),
		errors.Is(err, engine.ErrInvalidRequest), errors.Is(err, engine.ErrInvalidExperimentState),
		errors.Is(err, engine.ErrAllowedToolsApprovalRequired),
		errors.Is(err, review.ErrInvalidReviewRequest), errors.Is(err, review.ErrInvalidGuideLayer),
		errors.Is(err, review.ErrEmptyGuideText), errors.Is(err, review.ErrInvalidTargetModel),
		errors.Is(err, analyse.ErrInvalidAnalysisRequest), errors.Is(err, analyse.ErrInvalidClaimLinkRule),
		errors.Is(err, analyse.ErrInvalidSuggestionRequest), errors.Is(err, analyse.ErrAuthorApprovalRequired),
		errors.Is(err, analyse.ErrInvalidRuleEvidence), errors.Is(err, analyse.ErrInvalidTextEdit),
		errors.Is(err, publish.ErrUnsupportedTargetFormat), errors.Is(err, publish.ErrInvalidPackage),
		errors.Is(err, publish.ErrInvalidSkillName), errors.Is(err, publish.ErrInvalidOwnerRepo),
		errors.Is(err, publish.ErrInvalidPublishMode), errors.Is(err, publish.ErrInvalidGitRef),
		errors.Is(err, publish.ErrConfirmationRequired), errors.Is(err, publish.ErrUnsupportedClient),
		errors.Is(err, tutorial.ErrMCPServersForbidden), errors.Is(err, tutorial.ErrUninstalledPluginGrader),
		errors.Is(err, tutorial.ErrInvalidWorkshop), errors.Is(err, tutorial.ErrInvalidCostCap),
		errors.Is(err, plugins.ErrGitCloneFailed),
		errors.Is(err, backup.ErrInvalidBackupRequest), errors.Is(err, backup.ErrUnsupportedTarType),
		errors.Is(err, backup.ErrDuplicateTarEntry), errors.Is(err, backup.ErrRestoreLimitExceeded),
		errors.Is(err, backup.ErrInvalidRecoveryCode), errors.Is(err, backup.ErrInvalidRestoreRequest),
		errors.Is(err, backup.ErrTargetInsideGitRepo), errors.Is(err, backup.ErrTargetDirNotEmpty),
		errors.Is(err, backup.ErrMissingManifest), errors.Is(err, backup.ErrMissingSnapshotDB),
		errors.Is(err, backup.ErrInvalidManifest), errors.Is(err, backup.ErrTableCountMismatch),
		errors.Is(err, backup.ErrBlobHashMismatch), errors.Is(err, backup.ErrMissingRestoredBlob),
		errors.Is(err, backup.ErrDBIntegrityFailed),
		errors.Is(err, zsync.ErrInvalidBlobKey), errors.Is(err, zsync.ErrUnsyncedTable):
		writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), details)

	// 429 Rate limit
	case errors.Is(err, plugins.ErrRateLimitExceeded):
		writeError(w, r, http.StatusTooManyRequests, CodeRateLimitExceeded, err.Error(), details)

	default:
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, err.Error(), details)
	}
}
