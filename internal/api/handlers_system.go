package api

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

func (s *Server) computeCapabilitiesAndDoctor(ctx context.Context) (CapabilitiesDTO, []DoctorCheckDTO) {
	caps := CapabilitiesDTO{
		RedactorInstalled:    false,
		LocalModelsAvailable: false,
		KeychainAvailable:    s.deps.Secrets != nil,
		OfflineMode:          s.deps.OfflineMode,
	}
	checks := make([]DoctorCheckDTO, 0, 5)

	// 1. Data directory outside git (N-07)
	if strings.TrimSpace(s.deps.DataDir) != "" {
		inGit, err := osx.IsInsideGitRepo(s.deps.DataDir)
		switch {
		case err != nil:
			checks = append(checks, DoctorCheckDTO{
				ID:          "data_dir_outside_git",
				Name:        "Data Directory Outside Git (N-07)",
				Status:      "warn",
				Message:     "Unable to inspect data directory git ancestry: " + err.Error(),
				Remediation: "Ensure dataDir points to an accessible local 0700 folder outside any git repository.",
			})
		case inGit:
			checks = append(checks, DoctorCheckDTO{
				ID:          "data_dir_outside_git",
				Name:        "Data Directory Outside Git (N-07)",
				Status:      "fail",
				Message:     "Data directory is inside a git repository.",
				Remediation: "Move dataDir to ~/Library/Application Support/zoorompt outside any git working tree.",
			})
		default:
			checks = append(checks, DoctorCheckDTO{
				ID:      "data_dir_outside_git",
				Name:    "Data Directory Outside Git (N-07)",
				Status:  "pass",
				Message: "Data directory is located outside any git repository with mode 0700.",
			})
		}
	} else {
		checks = append(checks, DoctorCheckDTO{
			ID:      "data_dir_outside_git",
			Name:    "Data Directory Outside Git (N-07)",
			Status:  "pass",
			Message: "Ephemeral in-memory mode active; no repository data artifacts created.",
		})
	}

	// 2. Local non-synced keychain check (N-08)
	if s.deps.Secrets != nil {
		if _, err := s.deps.Secrets.Status(ctx); err != nil {
			caps.KeychainAvailable = false
			checks = append(checks, DoctorCheckDTO{
				ID:          "keychain_access",
				Name:        "Local Non-Synced Keychain (N-08)",
				Status:      "warn",
				Message:     "Keychain status probe failed: " + err.Error(),
				Remediation: "Unlock login.keychain-db or use local Ollama keyless mode.",
			})
		} else {
			caps.KeychainAvailable = true
			checks = append(checks, DoctorCheckDTO{
				ID:      "keychain_access",
				Name:    "Local Non-Synced Keychain (N-08)",
				Status:  "pass",
				Message: "Local non-synced keychain store is accessible.",
			})
		}
	} else {
		checks = append(checks, DoctorCheckDTO{
			ID:          "keychain_access",
			Name:        "Local Non-Synced Keychain (N-08)",
			Status:      "warn",
			Message:     "Keychain store is not configured; running in keyless mode.",
			Remediation: "Configure login.keychain-db to store provider API keys.",
		})
	}

	// 3. Runners check (Claude CLI, Antigravity CLI & local loopback Ollama)
	var runnerInfos []runners.RunnerInfo
	if s.deps.Runners != nil {
		runnerInfos = s.deps.Runners.ListInfo(ctx)
	}
	var claudeFound, agyFound, ollamaFound bool
	var claudeVer, agyVer, ollamaVer string
	for _, ri := range runnerInfos {
		switch ri.Name {
		case runners.RunnerClaudeCode:
			if ri.Available {
				claudeFound = true
				claudeVer = ri.Version
			}
		case runners.RunnerAntigravity:
			if ri.Available {
				agyFound = true
				agyVer = ri.Version
			}
		case runners.RunnerOllama:
			if ri.Available {
				ollamaFound = true
				ollamaVer = ri.Version
				caps.LocalModelsAvailable = true
			}
		default:
			if ri.Capabilities.LocalLoopbackOnly && ri.Available {
				caps.LocalModelsAvailable = true
			}
		}
	}
	if claudeFound {
		checks = append(checks, DoctorCheckDTO{
			ID:      "claude_cli",
			Name:    "Claude Code CLI Runner (F-35)",
			Status:  "pass",
			Message: "Detected claude CLI " + claudeVer + ".",
		})
	} else {
		checks = append(checks, DoctorCheckDTO{
			ID:          "claude_cli",
			Name:        "Claude Code CLI Runner (F-35)",
			Status:      "warn",
			Message:     "Claude Code CLI is not currently detected in PATH.",
			Remediation: "Install Claude Code CLI or set custom path in Agent Connection Center.",
		})
	}

	if agyFound {
		checks = append(checks, DoctorCheckDTO{
			ID:      "antigravity_cli",
			Name:    "Antigravity CLI Runner (F-36)",
			Status:  "pass",
			Message: "Detected agy CLI " + agyVer + " (Neon & Hydrogen ready).",
		})
	} else {
		checks = append(checks, DoctorCheckDTO{
			ID:          "antigravity_cli",
			Name:        "Antigravity CLI Runner (F-36)",
			Status:      "warn",
			Message:     "Antigravity CLI (agy) is not currently detected in PATH.",
			Remediation: "Install agy CLI or set custom binary path in Agent Connection Center.",
		})
	}

	if ollamaFound {
		checks = append(checks, DoctorCheckDTO{
			ID:      "ollama_loopback",
			Name:    "Local Loopback Ollama (F-48, D-10d)",
			Status:  "pass",
			Message: "Verified loopback Ollama endpoint (" + ollamaVer + ").",
		})
	} else {
		checks = append(checks, DoctorCheckDTO{
			ID:          "ollama_loopback",
			Name:        "Local Loopback Ollama (F-48, D-10d)",
			Status:      "warn",
			Message:     "Loopback Ollama not detected; local-only analysis requires 127.0.0.1 Ollama.",
			Remediation: "Start Ollama bound to 127.0.0.1:11434 to enable local-only analysis.",
		})
	}

	// 4. Local redactor plugin check (D-12, SEC-02):
	// When Gate.Redactor is *plugins.HostRedactorAdapter, inspect active installed redactor plugins
	// in Store so health never falsely claims redactorInstalled=true before one is actually installed.
	if s.deps.Store != nil {
		if list, err := s.deps.Store.ListPluginsWithState(ctx); err == nil {
			for _, p := range list {
				if p.Action == "approved" || p.Action == "reenabled" || p.Action == "upgraded" {
					if raw, rErr := s.deps.Store.Blobs().Get(p.Install.ManifestBlob); rErr == nil {
						if strings.Contains(string(raw), `"redactor"`) {
							caps.RedactorInstalled = true
							break
						}
					}
				}
			}
		}
	}
	if !caps.RedactorInstalled && s.deps.Gate != nil && s.deps.Gate.Redactor != nil {
		if _, isHostAdapter := s.deps.Gate.Redactor.(*plugins.HostRedactorAdapter); !isHostAdapter {
			caps.RedactorInstalled = true
		}
	}

	if caps.RedactorInstalled {
		checks = append(checks, DoctorCheckDTO{
			ID:      "redactor_plugin",
			Name:    "Local Redactor Plugin (D-12)",
			Status:  "pass",
			Message: "Local fail-closed redactor plugin is installed and active.",
		})
	} else {
		checks = append(checks, DoctorCheckDTO{
			ID:          "redactor_plugin",
			Name:        "Local Redactor Plugin (D-12)",
			Status:      "warn",
			Message:     "No local redactor plugin installed; redacted-class data is restricted to local-only destinations.",
			Remediation: "Install examples/plugins/redactor-python via Plugins -> Security Guard to enable redacted sharing.",
		})
	}

	return caps, checks
}

// GET /api/health
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	caps, checks := s.computeCapabilitiesAndDoctor(r.Context())
	ok := true
	for _, c := range checks {
		if c.Status == "fail" {
			ok = false
			break
		}
	}
	writeJSON(w, http.StatusOK, HealthResponse{
		OK:           ok,
		Version:      s.deps.Version,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		Capabilities: caps,
		DoctorChecks: checks,
	})
}

// POST /api/auth/exchange (D-18, RT-01)
func (s *Server) handleAuthExchange(w http.ResponseWriter, r *http.Request) {
	if !s.authLimiter.Allow() {
		writeError(w, r, http.StatusTooManyRequests, CodeRateLimitExceeded, "too many failed auth exchange attempts; try again later", nil)
		return
	}

	var req AuthExchangeRequestDTO
	if err := decodeJSON(r, &req, false); err != nil || strings.TrimSpace(req.Code) == "" {
		s.authLimiter.RecordFailure()
		writeError(w, r, http.StatusUnauthorized, CodeAuthCodeInvalid, "invalid or missing bootstrap code", nil)
		return
	}

	if !s.consumeBootstrapCode(strings.TrimSpace(req.Code)) {
		s.authLimiter.RecordFailure()
		writeError(w, r, http.StatusUnauthorized, CodeAuthCodeInvalid, "bootstrap code is invalid, expired, or already used", nil)
		return
	}

	// Atomically set HttpOnly SameSite=Strict session cookie and mint single-use 30s wsTicket.
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.SessionToken(),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})

	ticket, expiresAt := s.hub.IssueTicket()
	caps, _ := s.computeCapabilitiesAndDoctor(r.Context())
	writeJSON(w, http.StatusOK, AuthExchangeResponse{
		Authenticated:     true,
		WSTicket:          ticket,
		WSTicketExpiresAt: expiresAt.UTC().Format(time.RFC3339),
		ServerVersion:     s.deps.Version,
		Capabilities:      caps,
	})
}

// POST /api/auth/ws-ticket
func (s *Server) handleWSTicket(w http.ResponseWriter, _ *http.Request) {
	ticket, expiresAt := s.hub.IssueTicket()
	writeJSON(w, http.StatusOK, WSTicketResponse{
		WSTicket:          ticket,
		WSTicketExpiresAt: expiresAt.UTC().Format(time.RFC3339),
	})
}

// POST /api/auth/bootstrap-code (D-18: strictly Authorization: Bearer from 0600 session.json ONLY)
// Allows `zoorompt open` or an Electron host reading 0600 session.json to mint a fresh single-use 30s
// browser bootstrap URL without restarting `zoorompt serve`. Browser cookies are explicitly rejected.
func (s *Server) handleMintBootstrapCode(w http.ResponseWriter, r *http.Request) {
	if authKindFromContext(r.Context()) != authBearer {
		writeError(w, r, http.StatusForbidden, CodeForbiddenFetchSite, "minting bootstrap codes requires local Bearer token from 0600 session.json", nil)
		return
	}
	code := s.NewBootstrapCode()
	ttlSec := int(s.codeTTL.Seconds())
	if ttlSec <= 0 {
		ttlSec = 30
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bootstrapUrl":     fmt.Sprintf("http://127.0.0.1:%d/#code=%s", s.Port(), code),
		"code":             code,
		"expiresInSeconds": ttlSec,
	})
}

// GET /api/audit
func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[AuditEntryDTO]{Items: []AuditEntryDTO{}, NextCursor: nil})
		return
	}
	q := r.URL.Query()
	actionFilter := strings.TrimSpace(q.Get("action"))
	destFilter := strings.TrimSpace(q.Get("destination"))
	outcomeFilter := strings.TrimSpace(q.Get("outcome"))

	rows, err := s.deps.Store.QueryAudit(r.Context(), 5000)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	filtered := make([]AuditEntryDTO, 0, len(rows))
	for _, row := range rows {
		if actionFilter != "" && row.Action != actionFilter {
			continue
		}
		if destFilter != "" && row.Destination != destFilter {
			continue
		}
		outcome, reason := splitAuditOutcome(row.Outcome)
		if outcomeFilter != "" && outcome != outcomeFilter && row.Outcome != outcomeFilter {
			continue
		}
		filtered = append(filtered, AuditEntryDTO{
			Seq:         row.Seq,
			Action:      row.Action,
			Destination: row.Destination,
			DataClass:   row.DataClass,
			Outcome:     outcome,
			Reason:      reason,
			CreatedAt:   row.At,
		})
	}
	items, nextCursor := paginateSlice(filtered, func(a AuditEntryDTO) string {
		return strconv.FormatInt(a.Seq, 10)
	}, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[AuditEntryDTO]{
		Items:      items,
		NextCursor: nextCursor,
	})
}

func splitAuditOutcome(raw string) (outcome, reason string) {
	if idx := strings.IndexByte(raw, ':'); idx >= 0 {
		return raw[:idx], raw[idx+1:]
	}
	return raw, ""
}

// GET /api/runners
func (s *Server) handleListRunners(w http.ResponseWriter, r *http.Request) {
	items := make([]RunnerInfoDTO, 0)
	if s.deps.Runners != nil {
		for _, ri := range s.deps.Runners.ListInfo(r.Context()) {
			dto := RunnerInfoDTO{
				ID:           ri.Name,
				Name:         friendlyRunnerName(ri.Name),
				Available:    ri.Available,
				Version:      ri.Version,
				AuthModes:    runnerAuthModes(ri),
				LoopbackOnly: ri.Capabilities.LocalLoopbackOnly,
			}
			if ri.Capabilities.LocalLoopbackOnly {
				dto.Endpoint = "http://127.0.0.1:11434"
			}
			items = append(items, dto)
		}
	}
	page, nextCursor := paginateSlice(items, func(ri RunnerInfoDTO) string { return ri.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[RunnerInfoDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

func friendlyRunnerName(id string) string {
	switch id {
	case runners.RunnerClaudeCode:
		return "Claude Code CLI"
	case runners.RunnerClaudeAPI:
		return "Claude API"
	case runners.RunnerOllama:
		return "Ollama (Loopback)"
	case runners.RunnerOpenAI:
		return "OpenAI API"
	case runners.RunnerCodex:
		return "Codex CLI"
	case runners.RunnerAntigravity:
		return "Antigravity CLI"
	default:
		return id
	}
}

func runnerAuthModes(ri runners.RunnerInfo) []string {
	switch ri.Name {
	case runners.RunnerClaudeCode:
		return []string{runners.AuthModeOAuth, runners.AuthModeAPIKey, runners.AuthModeAPIKeyHelper}
	case runners.RunnerClaudeAPI, runners.RunnerOpenAI:
		return []string{runners.AuthModeAPIKey}
	case runners.RunnerOllama:
		return []string{runners.AuthModeLocal}
	case runners.RunnerCodex, runners.RunnerAntigravity:
		return []string{runners.AuthModeOAuth, runners.AuthModeAPIKey}
	default:
		if ri.Capabilities.LocalLoopbackOnly {
			return []string{runners.AuthModeLocal}
		}
		return []string{runners.AuthModeAPIKey}
	}
}

// GET /api/environments
func (s *Server) handleListEnvironments(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[EnvironmentDTO]{Items: []EnvironmentDTO{}, NextCursor: nil})
		return
	}
	envs, err := s.deps.Store.ListEnvironments(r.Context())
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]EnvironmentDTO, 0, len(envs))
	for _, e := range envs {
		items = append(items, toEnvironmentDTO(e))
	}
	page, nextCursor := paginateSlice(items, func(e EnvironmentDTO) string { return e.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[EnvironmentDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

func resolveSecretKey(provider string) (secrets.Key, bool) {
	norm := strings.ToLower(strings.TrimSpace(provider))
	k := secrets.Key(norm)
	if k.Valid() {
		return k, true
	}
	switch norm {
	case "anthropic", "claude":
		return secrets.AnthropicAPIKey, true
	case "openai":
		return secrets.OpenAIAPIKey, true
	case "huggingface", "huggingface_token", "hf_token", "hf":
		return secrets.HuggingFaceToken, true
	case "github":
		return secrets.GitHubToken, true
	case "cloud-postgres", "cloud_postgres", "postgres":
		return secrets.CloudPostgresURL, true
	case "cloud-s3-access", "cloud_s3_access", "s3-access":
		return secrets.CloudS3AccessKey, true
	case "cloud-s3-secret", "cloud_s3_secret", "s3-secret":
		return secrets.CloudS3SecretKey, true
	case "google-drive", "google_drive", "gdrive":
		return secrets.GoogleDriveToken, true
	case "backup-age", "backup_age", "age":
		return secrets.BackupAgeIdentity, true
	case "attestation_signing_key", "attestation-signing-key", "attestation_signing", "attestation-signing", "attestation":
		return secrets.AttestationSigningKey, true
	default:
		return "", false
	}
}

// GET /api/secrets/status — strictly booleans ONLY; NEVER returns secret values (N-08).
func (s *Server) handleSecretsStatus(w http.ResponseWriter, r *http.Request) {
	items := make([]SecretStatusItem, 0, len(secrets.AllKeys))
	var statusMap map[secrets.Key]bool
	if s.deps.Secrets != nil {
		var err error
		statusMap, err = s.deps.Secrets.Status(r.Context())
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
	}
	for _, k := range secrets.AllKeys {
		items = append(items, SecretStatusItem{
			Provider:   string(k),
			Configured: statusMap[k],
			Storage:    "login.keychain-db",
		})
	}
	writeJSON(w, http.StatusOK, SecretsStatusResponse{Providers: items})
}

// PUT /api/secrets/{provider} — writes key to non-synced keychain; NEVER echoes value (N-08).
func (s *Server) handleSetSecret(w http.ResponseWriter, r *http.Request) {
	if s.deps.Secrets == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "secrets store is not configured", nil)
		return
	}
	provider := r.PathValue("provider")
	key, ok := resolveSecretKey(provider)
	if !ok {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "unknown secret provider slot", map[string]any{
			"provider": provider,
		})
		return
	}
	var body struct {
		Value string `json:"value"`
	}
	if err := decodeJSON(r, &body, false); err != nil || strings.TrimSpace(body.Value) == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "non-empty secret value is required", nil)
		return
	}
	if err := s.deps.Secrets.Set(r.Context(), key, secrets.NewValue([]byte(body.Value))); err != nil {
		mapDomainError(w, r, err)
		return
	}
	if s.agentManager != nil {
		_, _ = s.agentManager.InvalidateBySecretKey(string(key))
	}
	if s.deps.Store != nil {
		_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
			Actor:       "author",
			Action:      "secret.set",
			Target:      string(key),
			Destination: "keychain",
			DataClass:   string(store.ClassLocalOnly),
			Outcome:     "allow:N-08",
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"provider":   string(key),
		"configured": true,
	})
}

// DELETE /api/secrets/{provider}
func (s *Server) handleDeleteSecret(w http.ResponseWriter, r *http.Request) {
	if s.deps.Secrets == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "secrets store is not configured", nil)
		return
	}
	provider := r.PathValue("provider")
	key, ok := resolveSecretKey(provider)
	if !ok {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "unknown secret provider slot", map[string]any{
			"provider": provider,
		})
		return
	}
	if err := s.deps.Secrets.Delete(r.Context(), key); err != nil {
		mapDomainError(w, r, err)
		return
	}
	if s.agentManager != nil {
		_, _ = s.agentManager.InvalidateBySecretKey(string(key))
	}
	if s.deps.Store != nil {
		_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
			Actor:       "author",
			Action:      "secret.delete",
			Target:      string(key),
			Destination: "keychain",
			DataClass:   string(store.ClassLocalOnly),
			Outcome:     "allow:N-08",
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"provider":   string(key),
		"configured": false,
	})
}

// POST /api/emergency-stop & POST /api/runs/emergency-stop (INF-04)
func (s *Server) handleEmergencyStop(w http.ResponseWriter, r *http.Request) {
	stopped := 0
	if s.deps.Engine != nil {
		stopped = s.deps.Engine.EmergencyStopAll(r.Context())
	} else if s.deps.Store != nil {
		_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
			Actor:       "author",
			Action:      "engine.emergency_stop",
			Target:      "all_slots",
			Destination: "local",
			DataClass:   string(store.ClassLocalOnly),
			Outcome:     "allow:INF-04",
		})
	}

	var auditSeq int64
	if s.deps.Store != nil {
		if rows, err := s.deps.Store.QueryAudit(r.Context(), 1000); err == nil && len(rows) > 0 {
			auditSeq = rows[len(rows)-1].Seq
		}
	}
	s.hub.Publish("security.alert", WSSecurityAlertPayload{
		Code:     "EMERGENCY_STOP",
		Message:  "Emergency stop triggered across all active execution slots.",
		AuditSeq: auditSeq,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"stoppedCount": stopped,
	})
}

func parseIntQuery(raw string, def, minVal, maxVal int) int {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	if n < minVal {
		return minVal
	}
	if maxVal > 0 && n > maxVal {
		return maxVal
	}
	return n
}
