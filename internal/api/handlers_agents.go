package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	agentconfig "github.com/0xmhha/zoorompt/internal/agent/config"
	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	agentmanager "github.com/0xmhha/zoorompt/internal/agent/manager"
	"github.com/0xmhha/zoorompt/internal/store"
)

// ============================================================================
// Unified Agent Manager Handlers (/api/agents/*)
// ============================================================================

// AgentWorkspaceCheckRequestDTO configures POST /api/agents/workspace/check.
type AgentWorkspaceCheckRequestDTO struct {
	Path            string `json:"path"`
	CreateIfMissing bool   `json:"createIfMissing,omitempty"`
}

func decodeStrictJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body is empty")
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errors.New("request body is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON content")
	}
	return nil
}

// GET /api/agents/providers
func (s *Server) handleListAgentProviders(w http.ResponseWriter, r *http.Request) {
	if s.agentManager == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "agent manager is not initialized", nil)
		return
	}

	q := r.URL.Query()
	rawCat := strings.ToLower(strings.TrimSpace(q.Get("category")))
	if rawCat != "" && rawCat != string(contracts.CategoryClient) && rawCat != string(contracts.CategoryAPI) {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, fmt.Sprintf("invalid category filter %q: must be %q or %q", rawCat, contracts.CategoryClient, contracts.CategoryAPI), map[string]any{
			"category": rawCat,
		})
		return
	}

	verifiedRaw := strings.ToLower(strings.TrimSpace(q.Get("verifiedOnly")))
	verifiedOnly := verifiedRaw == "true" || verifiedRaw == "1"

	resp, err := s.agentManager.ListProviders(r.Context(), agentmanager.ListProvidersOptions{
		Category:     contracts.Category(rawCat),
		VerifiedOnly: verifiedOnly,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/agents/config
func (s *Server) handleGetAgentConfig(w http.ResponseWriter, r *http.Request) {
	if s.agentManager == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "agent manager is not initialized", nil)
		return
	}
	writeJSON(w, http.StatusOK, s.agentManager.GetConfig())
}

// PUT /api/agents/config
func (s *Server) handleSaveAgentConfig(w http.ResponseWriter, r *http.Request) {
	if s.agentManager == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "agent manager is not initialized", nil)
		return
	}

	var req agentconfig.AgentConfig
	if err := decodeStrictJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid agent config payload: "+err.Error(), nil)
		return
	}

	rawCat := strings.ToLower(strings.TrimSpace(string(req.DefaultCategory)))
	if rawCat != "" && rawCat != string(contracts.CategoryClient) && rawCat != string(contracts.CategoryAPI) {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, fmt.Sprintf("invalid defaultCategory %q: must be %q or %q", rawCat, contracts.CategoryClient, contracts.CategoryAPI), map[string]any{
			"defaultCategory": rawCat,
		})
		return
	}
	req.DefaultCategory = contracts.Category(rawCat)

	saved, err := s.agentManager.SaveConfig(req)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	if s.deps.Store != nil {
		// Record non-secret summary only (N-08).
		summary := fmt.Sprintf(
			"defaultCategory=%s;defaultProviderId=%s;workspaceDir=%s",
			saved.DefaultCategory,
			saved.DefaultProviderID,
			saved.WorkspaceDir,
		)
		_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
			Actor:       "author",
			Action:      "agents.config_updated",
			Target:      summary,
			Destination: "local",
			DataClass:   string(store.ClassLocalOnly),
			Outcome:     "allow",
		})
	}

	writeJSON(w, http.StatusOK, saved)
}

// POST /api/agents/test
func (s *Server) handleTestAgentConnection(w http.ResponseWriter, r *http.Request) {
	if s.agentManager == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "agent manager is not initialized", nil)
		return
	}

	var req agentmanager.TestConnectionRequest
	if err := decodeStrictJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid agent connection test payload: "+err.Error(), nil)
		return
	}

	req.ProviderID = strings.TrimSpace(req.ProviderID)
	if req.ProviderID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "providerId is required", nil)
		return
	}

	res, err := s.agentManager.TestConnection(r.Context(), req)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	if s.deps.Store != nil {
		outcome := "failed"
		if res.OK {
			outcome = "ok"
		}
		dest := string(res.Category)
		if dest == "" {
			dest = "local"
		}
		_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
			Actor:       "author",
			Action:      "agents.connection_tested",
			Target:      res.ProviderID,
			Destination: dest,
			DataClass:   string(store.ClassShareable),
			Outcome:     outcome,
		})
	}

	writeJSON(w, http.StatusOK, res)
}

// POST /api/agents/workspace/check
func (s *Server) handleCheckAgentWorkspace(w http.ResponseWriter, r *http.Request) {
	if s.agentManager == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "agent manager is not initialized", nil)
		return
	}

	var req AgentWorkspaceCheckRequestDTO
	if err := decodeStrictJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid workspace check payload: "+err.Error(), nil)
		return
	}

	res, err := s.agentManager.CheckWorkspace(req.Path, req.CreateIfMissing)
	if err != nil {
		switch {
		case errors.Is(err, agentconfig.ErrForbiddenWorkspacePath):
			writeError(w, r, http.StatusForbidden, CodePrivatePathRefused, err.Error(), map[string]any{
				"path":         res.ConfiguredPath,
				"resolvedPath": res.ResolvedPath,
			})
		case errors.Is(err, agentconfig.ErrWorkspaceNotDirectory):
			writeError(w, r, http.StatusUnprocessableEntity, CodeValidationError, err.Error(), map[string]any{
				"path":         res.ConfiguredPath,
				"resolvedPath": res.ResolvedPath,
			})
		default:
			writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), map[string]any{
				"path": res.ConfiguredPath,
			})
		}
		return
	}

	writeJSON(w, http.StatusOK, res)
}
