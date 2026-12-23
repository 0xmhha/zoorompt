package publish

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Canonical GitHub publish modes (F-43, D-14).
const (
	PublishModePR      = "pr"
	PublishModeTag     = "tag"
	PublishModeRelease = "release"
)

// DefaultGitHubAPIBaseURL is the default REST API v3 endpoint for HTTPGitHubClient.
const DefaultGitHubAPIBaseURL = "https://api.github.com"

var (
	// ErrForcePushForbidden is returned whenever ForcePush is requested (F-43, D-14).
	ErrForcePushForbidden = errors.New("force push is forbidden for zoorompt releases (F-43, D-14)")
	// ErrDefaultBranchPushForbidden is returned whenever direct push to main/master or BaseBranch is requested (F-43, D-14).
	ErrDefaultBranchPushForbidden = errors.New("direct push to default branch is forbidden; open a PR from a new branch or tag a merged commit (F-43, D-14)")
	// ErrPublishApprovalRequired is returned when publish is triggered by an event/automation instead of explicit author approval.
	ErrPublishApprovalRequired = errors.New("GitHub publish requires explicit author approval and cannot be triggered by events (F-43, D-14)")
	// ErrInvalidOwnerRepo is returned for malformed owner/repo identifiers or embedded credentials (N-08).
	ErrInvalidOwnerRepo = errors.New("invalid GitHub owner/repo identifier")
	// ErrInvalidPublishMode is returned for unknown publish modes.
	ErrInvalidPublishMode = errors.New("invalid publish mode: must be pr, tag, or release")
	// ErrInvalidGitRef is returned for unsafe or malformed branch/tag/commit references.
	ErrInvalidGitRef = errors.New("invalid git branch, tag, or commit reference")
	// ErrGitHubTokenMissing is returned when secrets.GitHubToken is absent from the local keychain (N-08).
	ErrGitHubTokenMissing = errors.New("GitHub token is not configured in local keychain (N-08)")
)

var (
	ownerRepoSegRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	gitRefSafeRe   = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,128}$`)
	commitSHA40Re  = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
)

// CreatePRInput carries the parameters for creating a new feature branch, committing packaged files, and opening a PR.
type CreatePRInput struct {
	OwnerRepo  string            `json:"ownerRepo"`
	BaseBranch string            `json:"baseBranch"`
	HeadBranch string            `json:"headBranch"`
	Title      string            `json:"title"`
	Body       string            `json:"body"`
	CommitMsg  string            `json:"commitMsg"`
	Files      map[string][]byte `json:"-"`
}

// CreatePRResult reports the created GitHub pull request and head commit.
type CreatePRResult struct {
	PRNumber  int    `json:"prNumber"`
	PRURL     string `json:"prUrl"`
	GitRef    string `json:"gitRef"`
	CommitSHA string `json:"commitSha"`
}

// CreateTagOrReleaseInput carries the parameters for tagging or creating a GitHub Release on an existing merged commit.
type CreateTagOrReleaseInput struct {
	OwnerRepo     string `json:"ownerRepo"`
	TagName       string `json:"tagName"`
	TargetCommit  string `json:"targetCommit"`
	ReleaseName   string `json:"releaseName"`
	Body          string `json:"body"`
	CreateRelease bool   `json:"createRelease"`
	Draft         bool   `json:"draft,omitempty"`
	Prerelease    bool   `json:"prerelease,omitempty"`
}

// CreateTagOrReleaseResult reports the created GitHub tag and optional Release.
type CreateTagOrReleaseResult struct {
	TagName    string `json:"tagName"`
	GitRef     string `json:"gitRef"`
	CommitSHA  string `json:"commitSha"`
	ReleaseURL string `json:"releaseUrl,omitempty"`
}

// GitHubClient abstracts GitHub REST operations for PRs, tags, and releases (F-43).
// Implementations MUST authenticate via Authorization header from secrets.Store (never URL/argv, N-08)
// and NEVER force-push or push directly to default branches (D-14).
type GitHubClient interface {
	CreateBranchAndPR(ctx context.Context, in CreatePRInput) (CreatePRResult, error)
	CreateTagOrRelease(ctx context.Context, in CreateTagOrReleaseInput) (CreateTagOrReleaseResult, error)
}

// ProvenanceVerdict summarizes one shareable experiment verdict inside provenance_blob.
type ProvenanceVerdict struct {
	CaseID      string  `json:"caseId"`
	GraderID    string  `json:"graderId"`
	KA          int     `json:"kA"`
	NA          int     `json:"nA"`
	KB          int     `json:"kB"`
	NB          int     `json:"nB"`
	EnvFailures int     `json:"envFailures"`
	Result      string  `json:"result"`
	FisherP     float64 `json:"fisherP"`
}

// ProvenanceExperiment cites one verified shareable experiment inside provenance_blob.
type ProvenanceExperiment struct {
	ID            string              `json:"id"`
	ChangeID      string              `json:"changeId"`
	EnvironmentID string              `json:"environmentId"`
	Status        string              `json:"status"`
	Verdicts      []ProvenanceVerdict `json:"verdicts"`
}

// ProvenanceClaim cites one verified shareable claim inside provenance_blob.
type ProvenanceClaim struct {
	ID                   string `json:"id"`
	AnalysisID           string `json:"analysisId"`
	Status               string `json:"status"`
	Text                 string `json:"text"`
	FollowupExperimentID string `json:"followupExperimentId,omitempty"`
}

// ProvenanceCase cites one shareable test case inside provenance_blob.
type ProvenanceCase struct {
	ID    string `json:"id"`
	Suite string `json:"suite"`
}

// Provenance is the canonical JSON document stored in CAS as release.provenance_blob (F-43, D-14).
// Non-shareable experiments NEVER appear by name, ID, or quote — ONLY as ExcludedNonShareableCount.
type Provenance struct {
	SchemaVersion             int                    `json:"schemaVersion"`
	ProjectID                 string                 `json:"projectId"`
	VersionID                 string                 `json:"versionId"`
	ManifestBlob              string                 `json:"manifestBlob"`
	TargetFormat              string                 `json:"targetFormat"`
	PackageDigest             string                 `json:"packageDigest"`
	DataClass                 store.DataClass        `json:"dataClass"`
	GeneratedAt               string                 `json:"generatedAt"`
	Experiments               []ProvenanceExperiment `json:"experiments"`
	Claims                    []ProvenanceClaim      `json:"claims"`
	Cases                     []ProvenanceCase       `json:"cases"`
	ExcludedNonShareableCount int                    `json:"excludedNonShareableCount"`
	ExcludedNote              string                 `json:"excludedNote,omitempty"`
}

// GitHubPublishRequest configures a shareable-only GitHub PR, Tag, or Release publish (F-43, D-14, RT-12).
type GitHubPublishRequest struct {
	Store  *store.Store `json:"-"`
	Gate   *egress.Gate `json:"-"`
	Client GitHubClient `json:"-"`

	ProjectID    string `json:"projectId"`
	VersionID    string `json:"versionId"`
	TargetFormat string `json:"targetFormat"` // claude-plugin | codex-skill | agy-plugin
	OwnerRepo    string `json:"ownerRepo"`    // "<owner>/<repo>"
	Mode         string `json:"mode"`         // "pr" | "tag" | "release"

	// PR mode parameters.
	BaseBranch string `json:"baseBranch,omitempty"` // defaults to "main"
	Branch     string `json:"branch,omitempty"`     // new feature branch (NEVER main/master/baseBranch)
	Title      string `json:"title,omitempty"`
	Body       string `json:"body,omitempty"`
	CommitMsg  string `json:"commitMsg,omitempty"`

	// Tag / Release mode parameters (targets an already-merged commit).
	TagName     string `json:"tagName,omitempty"`
	CommitSHA   string `json:"commitSha,omitempty"`
	ReleaseName string `json:"releaseName,omitempty"`
	Draft       bool   `json:"draft,omitempty"`
	Prerelease  bool   `json:"prerelease,omitempty"`

	// Forbidden / safety guard flags.
	ForcePush        bool `json:"forcePush,omitempty"`        // ALWAYS refused (ErrForcePushForbidden)
	DirectPush       bool `json:"directPush,omitempty"`       // ALWAYS refused (ErrDefaultBranchPushForbidden)
	TriggeredByEvent bool `json:"triggeredByEvent,omitempty"` // ALWAYS refused (ErrPublishApprovalRequired)

	// Packaging metadata overrides.
	SkillName   string `json:"skillName,omitempty"`
	Description string `json:"description,omitempty"`
	SemVer      string `json:"semVer,omitempty"`
	Publisher   string `json:"publisher,omitempty"`
	Actor       string `json:"actor,omitempty"`

	// Provenance citations: EVERY cited object MUST be shareable (D-14, RT-12).
	Citations store.ReleaseCitations `json:"citations"`
	// ExcludedNonShareableCount records an anonymous count of non-shareable experiments NOT cited (never named/quoted).
	ExcludedNonShareableCount int `json:"excludedNonShareableCount,omitempty"`
}

// PublishGitHub enforces F-43, D-14, and RT-12 before publishing a shareable release to GitHub:
//  1. Refuses event triggers, ForcePush, and direct default-branch pushes (main/master/BaseBranch).
//  2. Computes maxClass via Store.EffectiveReleaseClass across project, version, and EVERY cited object.
//  3. Evaluates egress.Gate.Prepare(DestGitHub, PurposePublish, maxClass) — Row 17 denies redacted &
//     local-only with egress.ErrShareableOnlyRequired and writes an audit row (RT-12).
//  4. Builds provenance_blob citing ONLY shareable objects with anonymous ExcludedNonShareableCount.
//  5. Invokes GitHubClient (PR from new branch OR Tag/Release on merged commit).
//  6. Persists provenance_blob to CAS and saves an immutable store.Release row (N-04).
func PublishGitHub(ctx context.Context, req GitHubPublishRequest) (store.Release, error) {
	if req.Store == nil {
		return store.Release{}, errors.New("store is nil")
	}
	if req.Client == nil {
		return store.Release{}, errors.New("github client is nil")
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		return store.Release{}, errors.New("projectID is required")
	}
	if strings.TrimSpace(req.VersionID) == "" {
		return store.Release{}, errors.New("versionID is required")
	}
	if !ValidTargetFormat(req.TargetFormat) {
		return store.Release{}, fmt.Errorf("%w: %q", ErrUnsupportedTargetFormat, req.TargetFormat)
	}
	if req.ExcludedNonShareableCount < 0 {
		return store.Release{}, errors.New("excludedNonShareableCount must be >= 0")
	}

	// Hard author-approval and git safety guards (F-43, D-14).
	if req.TriggeredByEvent {
		return store.Release{}, ErrPublishApprovalRequired
	}
	if req.ForcePush {
		return store.Release{}, ErrForcePushForbidden
	}
	if req.DirectPush {
		return store.Release{}, ErrDefaultBranchPushForbidden
	}

	ownerRepo, err := validateOwnerRepo(req.OwnerRepo)
	if err != nil {
		return store.Release{}, err
	}

	baseBranch := strings.TrimSpace(req.BaseBranch)
	if baseBranch == "" {
		baseBranch = "main"
	}
	baseBranch = stripHeadsPrefix(baseBranch)

	// Reject any attempt to push directly to default branch (main/master or BaseBranch).
	if strings.TrimSpace(req.Branch) != "" {
		if isDefaultBranch(req.Branch, baseBranch) {
			return store.Release{}, fmt.Errorf("%w: branch %q", ErrDefaultBranchPushForbidden, req.Branch)
		}
	}

	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		if strings.TrimSpace(req.TagName) != "" {
			mode = PublishModeRelease
		} else {
			mode = PublishModePR
		}
	}
	switch mode {
	case PublishModePR:
		branch := stripHeadsPrefix(strings.TrimSpace(req.Branch))
		if branch == "" {
			return store.Release{}, fmt.Errorf("%w: feature branch name is required for PR publish", ErrInvalidGitRef)
		}
		if isDefaultBranch(branch, baseBranch) {
			return store.Release{}, fmt.Errorf("%w: branch %q", ErrDefaultBranchPushForbidden, req.Branch)
		}
		if err := validateGitRefName(branch); err != nil {
			return store.Release{}, err
		}
		if err := validateGitRefName(baseBranch); err != nil {
			return store.Release{}, err
		}
	case PublishModeTag, PublishModeRelease:
		tag := stripTagsPrefix(strings.TrimSpace(req.TagName))
		if tag == "" || strings.HasPrefix(req.TagName, "refs/heads/") {
			return store.Release{}, fmt.Errorf("%w: valid tagName is required for tag/release mode", ErrInvalidGitRef)
		}
		if isDefaultBranch(tag, baseBranch) {
			return store.Release{}, fmt.Errorf("%w: tag %q conflicts with default branch", ErrDefaultBranchPushForbidden, req.TagName)
		}
		if err := validateGitRefName(tag); err != nil {
			return store.Release{}, err
		}
		if !commitSHA40Re.MatchString(strings.TrimSpace(req.CommitSHA)) {
			return store.Release{}, fmt.Errorf("%w: 40-hex merged commitSha is required for tag/release mode", ErrInvalidGitRef)
		}
	default:
		return store.Release{}, fmt.Errorf("%w: %q", ErrInvalidPublishMode, mode)
	}

	gate := req.Gate
	if gate == nil {
		gate = egress.NewGate(req.Store, nil, nil)
	}

	// Verify version exists and derive D-10f effective class across project, version, and EVERY cited object.
	pv, err := req.Store.GetPromptVersion(ctx, req.VersionID)
	if err != nil {
		return store.Release{}, fmt.Errorf("load prompt_version %s: %w", req.VersionID, err)
	}

	maxClass, err := req.Store.EffectiveReleaseClass(ctx, req.ProjectID, req.VersionID, req.Citations)
	if err != nil {
		return store.Release{}, fmt.Errorf("compute effective release class: %w", err)
	}

	actor := req.Actor
	if actor == "" {
		actor = "author"
	}

	// Fast fail-closed Row 17 gate when non-shareable: NEVER hydrate or serialize non-shareable citations.
	if maxClass != store.ClassShareable {
		_, prepErr := gate.Prepare(ctx, egress.Request{
			Actor:       actor,
			Target:      req.VersionID,
			Destination: "github:" + ownerRepo,
			DestKind:    egress.DestGitHub,
			Purpose:     egress.PurposePublish,
			DataClass:   maxClass,
			ContentType: "application/json",
		}, nil)
		if prepErr != nil {
			return store.Release{}, prepErr
		}
		// Defensive fail-closed guard even if policy ever changed unexpectedly.
		return store.Release{}, fmt.Errorf("%w: effective class is %q", egress.ErrShareableOnlyRequired, maxClass)
	}

	// Build deterministic cross-vendor package in memory and validate before egress/publish.
	built, err := buildPackageInMemory(ctx, req.Store, BuildPackageRequest{
		VersionID:    req.VersionID,
		TargetFormat: req.TargetFormat,
		SkillName:    req.SkillName,
		Description:  req.Description,
		SemVer:       req.SemVer,
		Publisher:    req.Publisher,
		Actor:        actor,
		DryRun:       true,
	})
	if err != nil {
		return store.Release{}, err
	}
	valRes := ValidatePackage(req.TargetFormat, built.files)
	if !valRes.Valid {
		return store.Release{}, fmt.Errorf("%w: %s", ErrInvalidPackage, summarizeValidationErrors(valRes.Issues))
	}
	_, pkgDigest := summarizePackagedFiles(built.files, built.modes)

	// Hydrate shareable-only provenance JSON (non-shareable items represented ONLY by ExcludedNonShareableCount).
	prov, err := buildShareableProvenance(ctx, req.Store, pv, req, pkgDigest)
	if err != nil {
		return store.Release{}, err
	}
	provBytes, err := marshalCanonicalJSON(prov)
	if err != nil {
		return store.Release{}, fmt.Errorf("marshal provenance: %w", err)
	}

	// Authorize via egress.Gate Row 17 AND run INF-15 secret scan across BOTH provenance and packaged files.
	publishFiles := make(map[string][]byte, len(built.files)+1)
	for k, v := range built.files {
		publishFiles[k] = v
	}
	publishFiles[".zoorompt-provenance.json"] = provBytes

	egressPayload := serializeFilesForEgressScan(publishFiles)
	if _, err := gate.Prepare(ctx, egress.Request{
		Actor:       actor,
		Target:      req.VersionID,
		Destination: "github:" + ownerRepo,
		DestKind:    egress.DestGitHub,
		Purpose:     egress.PurposePublish,
		DataClass:   maxClass,
		ContentType: "application/json",
	}, egressPayload); err != nil {
		return store.Release{}, err
	}

	// Execute GitHub publish via pluggable GitHubClient (PR from new branch OR Tag/Release on merged commit).
	var (
		gitRef    string
		commitSHA string
	)
	switch mode {
	case PublishModePR:
		headBranch := stripHeadsPrefix(strings.TrimSpace(req.Branch))
		title := strings.TrimSpace(req.Title)
		if title == "" {
			title = fmt.Sprintf("release(%s): publish %s %s", req.TargetFormat, built.skillName, built.semVer)
		}
		commitMsg := strings.TrimSpace(req.CommitMsg)
		if commitMsg == "" {
			commitMsg = title
		}
		body := buildReleaseMarkdownBody(req.Body, prov)
		prRes, err := req.Client.CreateBranchAndPR(ctx, CreatePRInput{
			OwnerRepo:  ownerRepo,
			BaseBranch: baseBranch,
			HeadBranch: headBranch,
			Title:      title,
			Body:       body,
			CommitMsg:  commitMsg,
			Files:      publishFiles,
		})
		if err != nil {
			return store.Release{}, fmt.Errorf("github create branch and PR: %w", err)
		}
		gitRef = prRes.GitRef
		if gitRef == "" {
			gitRef = "refs/heads/" + headBranch
		}
		commitSHA = prRes.CommitSHA

	case PublishModeTag, PublishModeRelease:
		tagName := stripTagsPrefix(strings.TrimSpace(req.TagName))
		targetCommit := strings.ToLower(strings.TrimSpace(req.CommitSHA))
		releaseName := strings.TrimSpace(req.ReleaseName)
		if releaseName == "" {
			releaseName = fmt.Sprintf("%s %s", built.skillName, tagName)
		}
		body := buildReleaseMarkdownBody(req.Body, prov)
		tagRes, err := req.Client.CreateTagOrRelease(ctx, CreateTagOrReleaseInput{
			OwnerRepo:     ownerRepo,
			TagName:       tagName,
			TargetCommit:  targetCommit,
			ReleaseName:   releaseName,
			Body:          body,
			CreateRelease: mode == PublishModeRelease,
			Draft:         req.Draft,
			Prerelease:    req.Prerelease,
		})
		if err != nil {
			return store.Release{}, fmt.Errorf("github create tag/release: %w", err)
		}
		gitRef = tagRes.GitRef
		if gitRef == "" {
			gitRef = "refs/tags/" + tagName
		}
		commitSHA = tagRes.CommitSHA
		if commitSHA == "" {
			commitSHA = targetCommit
		}
	}

	// Persist provenance blob in CAS and immutable release row (N-04).
	provBlob, _, err := req.Store.Blobs().Put(provBytes)
	if err != nil {
		return store.Release{}, fmt.Errorf("store provenance blob: %w", err)
	}

	rel := store.Release{
		ID:             store.NewULID(),
		ProjectID:      req.ProjectID,
		VersionID:      req.VersionID,
		TargetFormat:   req.TargetFormat,
		RepoURL:        "https://github.com/" + ownerRepo,
		GitRef:         gitRef,
		CommitSHA:      commitSHA,
		ProvenanceBlob: provBlob,
		PublishedAt:    store.NowRFC3339(),
	}
	if err := req.Store.SaveRelease(ctx, rel); err != nil {
		return store.Release{}, fmt.Errorf("save release row: %w", err)
	}
	return rel, nil
}

func buildShareableProvenance(
	ctx context.Context,
	st *store.Store,
	pv store.PromptVersion,
	req GitHubPublishRequest,
	pkgDigest string,
) (Provenance, error) {
	prov := Provenance{
		SchemaVersion:             1,
		ProjectID:                 req.ProjectID,
		VersionID:                 req.VersionID,
		ManifestBlob:              pv.ManifestBlob,
		TargetFormat:              req.TargetFormat,
		PackageDigest:             pkgDigest,
		DataClass:                 store.ClassShareable,
		GeneratedAt:               store.NowRFC3339(),
		Experiments:               make([]ProvenanceExperiment, 0, len(req.Citations.ExperimentIDs)),
		Claims:                    make([]ProvenanceClaim, 0, len(req.Citations.ClaimIDs)),
		Cases:                     make([]ProvenanceCase, 0, len(req.Citations.CaseIDs)),
		ExcludedNonShareableCount: req.ExcludedNonShareableCount,
	}
	if req.ExcludedNonShareableCount > 0 {
		prov.ExcludedNote = fmt.Sprintf("%d further non-shareable experiment(s) not shown", req.ExcludedNonShareableCount)
	}

	// Hydrate verified shareable experiments.
	expIDs := uniqueSortedStrings(req.Citations.ExperimentIDs)
	for _, eid := range expIDs {
		cls, err := st.EffectiveExperimentClass(ctx, eid)
		if err != nil {
			return Provenance{}, err
		}
		if cls != store.ClassShareable {
			return Provenance{}, fmt.Errorf("%w: cited experiment %s is %s", egress.ErrShareableOnlyRequired, eid, cls)
		}
		exp, state, _, err := st.GetExperiment(ctx, eid)
		if err != nil {
			return Provenance{}, err
		}
		verdicts, err := st.ListExperimentVerdicts(ctx, eid)
		if err != nil {
			return Provenance{}, err
		}
		pVerdicts := make([]ProvenanceVerdict, 0, len(verdicts))
		for _, v := range verdicts {
			pVerdicts = append(pVerdicts, ProvenanceVerdict{
				CaseID:      v.CaseID,
				GraderID:    v.GraderID,
				KA:          v.KA,
				NA:          v.NA,
				KB:          v.KB,
				NB:          v.NB,
				EnvFailures: v.EnvFailures,
				Result:      v.Result,
				FisherP:     v.FisherP,
			})
		}
		prov.Experiments = append(prov.Experiments, ProvenanceExperiment{
			ID:            exp.ID,
			ChangeID:      exp.ChangeID,
			EnvironmentID: exp.EnvironmentID,
			Status:        state.Status,
			Verdicts:      pVerdicts,
		})
	}

	// Hydrate verified shareable claims.
	claimIDs := uniqueSortedStrings(req.Citations.ClaimIDs)
	for _, cid := range claimIDs {
		cls, err := st.EffectiveClaimClass(ctx, cid)
		if err != nil {
			return Provenance{}, err
		}
		if cls != store.ClassShareable {
			return Provenance{}, fmt.Errorf("%w: cited claim %s is %s", egress.ErrShareableOnlyRequired, cid, cls)
		}
		cws, err := st.GetClaim(ctx, cid)
		if err != nil {
			return Provenance{}, err
		}
		prov.Claims = append(prov.Claims, ProvenanceClaim{
			ID:                   cws.Claim.ID,
			AnalysisID:           cws.Claim.AnalysisID,
			Status:               cws.Status,
			Text:                 cws.Claim.Text,
			FollowupExperimentID: cws.FollowupExperimentID,
		})
	}

	// Hydrate verified shareable cases.
	caseIDs := uniqueSortedStrings(req.Citations.CaseIDs)
	for _, cid := range caseIDs {
		cls, err := st.EffectiveCaseClass(ctx, cid)
		if err != nil {
			return Provenance{}, err
		}
		if cls != store.ClassShareable {
			return Provenance{}, fmt.Errorf("%w: cited case %s is %s", egress.ErrShareableOnlyRequired, cid, cls)
		}
		c, err := st.GetCase(ctx, cid)
		if err != nil {
			return Provenance{}, err
		}
		prov.Cases = append(prov.Cases, ProvenanceCase{
			ID:    c.ID,
			Suite: c.Suite,
		})
	}

	return prov, nil
}

func buildReleaseMarkdownBody(customBody string, prov Provenance) string {
	var b strings.Builder
	if strings.TrimSpace(customBody) != "" {
		b.WriteString(strings.TrimSpace(customBody))
		b.WriteString("\n\n")
	}
	b.WriteString("## zoorompt Provenance (shareable)\n\n")
	b.WriteString(fmt.Sprintf("- Version ID: `%s`\n", prov.VersionID))
	b.WriteString(fmt.Sprintf("- Target Format: `%s`\n", prov.TargetFormat))
	b.WriteString(fmt.Sprintf("- Package Digest: `%s`\n", prov.PackageDigest))
	b.WriteString(fmt.Sprintf("- Cited Shareable Experiments: %d\n", len(prov.Experiments)))
	b.WriteString(fmt.Sprintf("- Cited Shareable Claims: %d\n", len(prov.Claims)))
	b.WriteString(fmt.Sprintf("- Cited Shareable Cases: %d\n", len(prov.Cases)))
	if prov.ExcludedNonShareableCount > 0 {
		b.WriteString(fmt.Sprintf("- Note: %s\n", prov.ExcludedNote))
	}
	return b.String()
}

// --- HTTPGitHubClient (Real REST API v3 Client, Keychain Bearer Header Only, N-08) ---

// HTTPGitHubClient implements GitHubClient over GitHub REST API v3 using secrets.GitHubToken
// strictly in the Authorization: Bearer header (NEVER in URLs, query params, or argv per N-08).
type HTTPGitHubClient struct {
	Secrets    *secrets.Store
	BaseURL    string // defaults to DefaultGitHubAPIBaseURL ("https://api.github.com")
	HTTPClient *http.Client
}

// NewHTTPGitHubClient constructs an HTTPGitHubClient wired to secStore.
// Enforces TLS 1.2+, Proxy: nil, and refuses HTTP redirects so Authorization headers can never
// be forwarded to a third-party host (SEC-04, N-08).
func NewHTTPGitHubClient(secStore *secrets.Store, baseURL string) *HTTPGitHubClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultGitHubAPIBaseURL
	}
	return &HTTPGitHubClient{
		Secrets: secStore,
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				Proxy: nil,
				TLSClientConfig: &tls.Config{
					MinVersion: tls.VersionTLS12,
				},
			},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return errors.New("HTTP redirects are refused for authenticated GitHub API requests")
			},
		},
	}
}

func isLoopbackGitHubHost(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	h := strings.Trim(u.Hostname(), "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// CreateBranchAndPR creates a new branch from BaseBranch via Git Data API (never force-updating any ref)
// and opens a GitHub Pull Request into BaseBranch.
func (c *HTTPGitHubClient) CreateBranchAndPR(ctx context.Context, in CreatePRInput) (CreatePRResult, error) {
	ownerRepo, err := validateOwnerRepo(in.OwnerRepo)
	if err != nil {
		return CreatePRResult{}, err
	}
	baseBranch := stripHeadsPrefix(strings.TrimSpace(in.BaseBranch))
	headBranch := stripHeadsPrefix(strings.TrimSpace(in.HeadBranch))
	if baseBranch == "" {
		baseBranch = "main"
	}
	if isDefaultBranch(headBranch, baseBranch) {
		return CreatePRResult{}, fmt.Errorf("%w: %q", ErrDefaultBranchPushForbidden, in.HeadBranch)
	}
	if err := validateGitRefName(baseBranch); err != nil {
		return CreatePRResult{}, err
	}
	if err := validateGitRefName(headBranch); err != nil {
		return CreatePRResult{}, err
	}

	token, err := c.loadToken(ctx)
	if err != nil {
		return CreatePRResult{}, err
	}

	// 1. Resolve base branch HEAD commit SHA.
	var baseRef struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.doJSON(ctx, token, http.MethodGet, fmt.Sprintf("/repos/%s/git/ref/heads/%s", ownerRepo, escapeRefPath(baseBranch)), nil, &baseRef); err != nil {
		return CreatePRResult{}, fmt.Errorf("fetch base ref %s: %w", baseBranch, err)
	}
	if baseRef.Object.SHA == "" {
		return CreatePRResult{}, errors.New("base branch ref response missing commit sha")
	}

	// 2. Resolve base commit tree SHA.
	var baseCommit struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := c.doJSON(ctx, token, http.MethodGet, fmt.Sprintf("/repos/%s/git/commits/%s", ownerRepo, baseRef.Object.SHA), nil, &baseCommit); err != nil {
		return CreatePRResult{}, fmt.Errorf("fetch base commit: %w", err)
	}

	// 3. Create Git blobs for each file in deterministic sorted order.
	type treeItem struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
		Type string `json:"type"`
		SHA  string `json:"sha"`
	}
	treeItems := make([]treeItem, 0, len(in.Files))
	for _, relPath := range sortedKeys(in.Files) {
		if err := validateSafeRelPOSIXPath(relPath); err != nil {
			return CreatePRResult{}, err
		}
		var blobResp struct {
			SHA string `json:"sha"`
		}
		blobReq := map[string]string{
			"content":  base64.StdEncoding.EncodeToString(in.Files[relPath]),
			"encoding": "base64",
		}
		if err := c.doJSON(ctx, token, http.MethodPost, fmt.Sprintf("/repos/%s/git/blobs", ownerRepo), blobReq, &blobResp); err != nil {
			return CreatePRResult{}, fmt.Errorf("create git blob %s: %w", relPath, err)
		}
		treeItems = append(treeItems, treeItem{
			Path: relPath,
			Mode: "100644",
			Type: "blob",
			SHA:  blobResp.SHA,
		})
	}

	// 4. Create new tree anchored on base tree.
	var newTree struct {
		SHA string `json:"sha"`
	}
	treeReq := map[string]any{
		"base_tree": baseCommit.Tree.SHA,
		"tree":      treeItems,
	}
	if err := c.doJSON(ctx, token, http.MethodPost, fmt.Sprintf("/repos/%s/git/trees", ownerRepo), treeReq, &newTree); err != nil {
		return CreatePRResult{}, fmt.Errorf("create git tree: %w", err)
	}

	// 5. Create commit.
	var newCommit struct {
		SHA string `json:"sha"`
	}
	commitReq := map[string]any{
		"message": in.CommitMsg,
		"tree":    newTree.SHA,
		"parents": []string{baseRef.Object.SHA},
	}
	if err := c.doJSON(ctx, token, http.MethodPost, fmt.Sprintf("/repos/%s/git/commits", ownerRepo), commitReq, &newCommit); err != nil {
		return CreatePRResult{}, fmt.Errorf("create git commit: %w", err)
	}

	// 6. Create NEW branch ref via POST /git/refs (strictly non-forcing; never PATCH with force=true).
	headRef := "refs/heads/" + headBranch
	refReq := map[string]string{
		"ref": headRef,
		"sha": newCommit.SHA,
	}
	if err := c.doJSON(ctx, token, http.MethodPost, fmt.Sprintf("/repos/%s/git/refs", ownerRepo), refReq, nil); err != nil {
		return CreatePRResult{}, fmt.Errorf("create branch ref %s: %w", headRef, err)
	}

	// 7. Open Pull Request into baseBranch.
	var prResp struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	prReq := map[string]string{
		"title": in.Title,
		"head":  headBranch,
		"base":  baseBranch,
		"body":  in.Body,
	}
	if err := c.doJSON(ctx, token, http.MethodPost, fmt.Sprintf("/repos/%s/pulls", ownerRepo), prReq, &prResp); err != nil {
		return CreatePRResult{}, fmt.Errorf("open pull request: %w", err)
	}

	return CreatePRResult{
		PRNumber:  prResp.Number,
		PRURL:     prResp.HTMLURL,
		GitRef:    headRef,
		CommitSHA: newCommit.SHA,
	}, nil
}

// CreateTagOrRelease creates a new git tag on an existing merged commit (non-forcing POST /git/refs)
// and optionally creates a GitHub Release attached to that tag.
func (c *HTTPGitHubClient) CreateTagOrRelease(ctx context.Context, in CreateTagOrReleaseInput) (CreateTagOrReleaseResult, error) {
	ownerRepo, err := validateOwnerRepo(in.OwnerRepo)
	if err != nil {
		return CreateTagOrReleaseResult{}, err
	}
	tagName := stripTagsPrefix(strings.TrimSpace(in.TagName))
	if err := validateGitRefName(tagName); err != nil {
		return CreateTagOrReleaseResult{}, err
	}
	if !commitSHA40Re.MatchString(strings.TrimSpace(in.TargetCommit)) {
		return CreateTagOrReleaseResult{}, fmt.Errorf("%w: targetCommit must be a 40-hex commit SHA", ErrInvalidGitRef)
	}
	targetSHA := strings.ToLower(strings.TrimSpace(in.TargetCommit))

	token, err := c.loadToken(ctx)
	if err != nil {
		return CreateTagOrReleaseResult{}, err
	}

	tagRef := "refs/tags/" + tagName
	refReq := map[string]string{
		"ref": tagRef,
		"sha": targetSHA,
	}
	if err := c.doJSON(ctx, token, http.MethodPost, fmt.Sprintf("/repos/%s/git/refs", ownerRepo), refReq, nil); err != nil {
		return CreateTagOrReleaseResult{}, fmt.Errorf("create tag ref %s: %w", tagRef, err)
	}

	res := CreateTagOrReleaseResult{
		TagName:   tagName,
		GitRef:    tagRef,
		CommitSHA: targetSHA,
	}

	if in.CreateRelease {
		var relResp struct {
			HTMLURL string `json:"html_url"`
		}
		relReq := map[string]any{
			"tag_name":         tagName,
			"target_commitish": targetSHA,
			"name":             in.ReleaseName,
			"body":             in.Body,
			"draft":            in.Draft,
			"prerelease":       in.Prerelease,
		}
		if err := c.doJSON(ctx, token, http.MethodPost, fmt.Sprintf("/repos/%s/releases", ownerRepo), relReq, &relResp); err != nil {
			return CreateTagOrReleaseResult{}, fmt.Errorf("create github release: %w", err)
		}
		res.ReleaseURL = relResp.HTMLURL
	}

	return res, nil
}

func (c *HTTPGitHubClient) loadToken(ctx context.Context) (secrets.Value, error) {
	if c.Secrets == nil {
		return secrets.Value{}, ErrGitHubTokenMissing
	}
	val, err := c.Secrets.Get(ctx, secrets.GitHubToken)
	if err != nil {
		if errors.Is(err, osx.ErrSecretNotFound) {
			return secrets.Value{}, ErrGitHubTokenMissing
		}
		return secrets.Value{}, err
	}
	return val, nil
}

func (c *HTTPGitHubClient) doJSON(ctx context.Context, token secrets.Value, method, apiPath string, reqBody, out any) error {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultGitHubAPIBaseURL
	}
	parsedBase, err := url.Parse(base)
	if err != nil {
		return fmt.Errorf("invalid github base URL: %w", err)
	}
	// Never permit credentials embedded in URLs (N-08).
	if parsedBase.User != nil || parsedBase.RawQuery != "" {
		return errors.New("github base URL must not contain credentials or query parameters (N-08)")
	}
	if parsedBase.Scheme != "https" {
		if parsedBase.Scheme != "http" || !isLoopbackGitHubHost(base) {
			return fmt.Errorf("github base URL must use https for non-loopback hosts (got %q)", parsedBase.Scheme)
		}
	}

	fullURL := base + apiPath
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return err
	}
	// N-08: token is placed EXCLUSIVELY in the Authorization header — never URL or argv.
	httpReq.Header.Set("Authorization", "Bearer "+token.RevealString())
	httpReq.Header.Set("Accept", "application/vnd.github+json")
	httpReq.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	httpReq.Header.Set("User-Agent", "zoorompt")
	if reqBody != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	client := c.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				Proxy: nil,
				TLSClientConfig: &tls.Config{
					MinVersion: tls.VersionTLS12,
				},
			},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return errors.New("HTTP redirects are refused for authenticated GitHub API requests")
			},
		}
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		return errors.New(secrets.RedactText(err.Error(), []secrets.Value{token}))
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		safeBody := secrets.RedactText(strings.TrimSpace(string(respBytes)), []secrets.Value{token})
		if len(safeBody) > 512 {
			safeBody = safeBody[:512]
		}
		return fmt.Errorf("github API %s %s returned HTTP %d: %s", method, apiPath, resp.StatusCode, safeBody)
	}
	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode github response for %s: %w", apiPath, err)
		}
	}
	return nil
}

// --- FakeGitHubClient (Deterministic Test Double) ---

// FakeGitHubClient is a thread-safe in-memory GitHubClient for unit and integration tests.
type FakeGitHubClient struct {
	mu       sync.Mutex
	PRCalls  []CreatePRInput
	TagCalls []CreateTagOrReleaseInput
	NextErr  error
}

// NewFakeGitHubClient creates an empty FakeGitHubClient.
func NewFakeGitHubClient() *FakeGitHubClient {
	return &FakeGitHubClient{}
}

func (f *FakeGitHubClient) CreateBranchAndPR(_ context.Context, in CreatePRInput) (CreatePRResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.NextErr != nil {
		return CreatePRResult{}, f.NextErr
	}
	// Deep copy files map so callers mutating later cannot affect recorded call.
	cpFiles := make(map[string][]byte, len(in.Files))
	for k, v := range in.Files {
		b := make([]byte, len(v))
		copy(b, v)
		cpFiles[k] = b
	}
	recorded := in
	recorded.Files = cpFiles
	f.PRCalls = append(f.PRCalls, recorded)

	prNum := len(f.PRCalls)
	shaSeed := fmt.Sprintf("pr:%s:%s:%d", in.OwnerRepo, in.HeadBranch, prNum)
	commitSHA := store.HashBytes([]byte(shaSeed))[:40]
	return CreatePRResult{
		PRNumber:  prNum,
		PRURL:     fmt.Sprintf("https://github.com/%s/pull/%d", in.OwnerRepo, prNum),
		GitRef:    "refs/heads/" + stripHeadsPrefix(in.HeadBranch),
		CommitSHA: commitSHA,
	}, nil
}

func (f *FakeGitHubClient) CreateTagOrRelease(_ context.Context, in CreateTagOrReleaseInput) (CreateTagOrReleaseResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.NextErr != nil {
		return CreateTagOrReleaseResult{}, f.NextErr
	}
	f.TagCalls = append(f.TagCalls, in)

	tagName := stripTagsPrefix(in.TagName)
	res := CreateTagOrReleaseResult{
		TagName:   tagName,
		GitRef:    "refs/tags/" + tagName,
		CommitSHA: strings.ToLower(in.TargetCommit),
	}
	if in.CreateRelease {
		res.ReleaseURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", in.OwnerRepo, tagName)
	}
	return res, nil
}

// --- GitHub Validation Helpers ---

func validateOwnerRepo(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, ":@?#\\ \t\r\n") {
		return "", fmt.Errorf("%w: %q", ErrInvalidOwnerRepo, raw)
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 {
		return "", fmt.Errorf("%w: expected owner/repo, got %q", ErrInvalidOwnerRepo, raw)
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || !ownerRepoSegRe.MatchString(p) {
			return "", fmt.Errorf("%w: %q", ErrInvalidOwnerRepo, raw)
		}
	}
	return parts[0] + "/" + parts[1], nil
}

func isDefaultBranch(branch, baseBranch string) bool {
	norm := strings.ToLower(stripHeadsPrefix(strings.TrimSpace(branch)))
	normBase := strings.ToLower(stripHeadsPrefix(strings.TrimSpace(baseBranch)))
	if norm == "main" || norm == "master" {
		return true
	}
	if normBase != "" && norm == normBase {
		return true
	}
	return false
}

func stripHeadsPrefix(ref string) string {
	return strings.TrimPrefix(ref, "refs/heads/")
}

func stripTagsPrefix(ref string) string {
	return strings.TrimPrefix(ref, "refs/tags/")
}

func validateGitRefName(ref string) error {
	if !gitRefSafeRe.MatchString(ref) {
		return fmt.Errorf("%w: %q", ErrInvalidGitRef, ref)
	}
	if strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") || strings.Contains(ref, "..") || strings.Contains(ref, "//") || strings.HasPrefix(ref, "-") {
		return fmt.Errorf("%w: %q", ErrInvalidGitRef, ref)
	}
	return nil
}

func escapeRefPath(ref string) string {
	segs := strings.Split(ref, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

func uniqueSortedStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
