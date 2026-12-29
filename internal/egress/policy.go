package egress

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/0xmhha/zoorompt/internal/store"
)

// DestinationKind enumerates every outbound destination class in docs/specs/06-security-matrix-and-redteam.md §1.
type DestinationKind string

const (
	DestModelProvider       DestinationKind = "model_provider"
	DestLoopbackModel       DestinationKind = "loopback_model"
	DestCloud               DestinationKind = "cloud"
	DestBackupLocal         DestinationKind = "backup:local_disk"
	DestBackupRemote        DestinationKind = "backup:remote"
	DestBackupStoragePlugin DestinationKind = "backup:storage_plugin"
	DestGitHub              DestinationKind = "github"
	DestExportLocal         DestinationKind = "export:local_nonsynced"
	DestExportShare         DestinationKind = "export:synced_or_share"
	DestExportTutorial      DestinationKind = "export:tutorial_step"
	DestPlugin              DestinationKind = "plugin"
	DestCaptureProxy        DestinationKind = "capture_proxy"
	DestContribution        DestinationKind = "contribution"
	DestCommunityFeed       DestinationKind = "community_feed"
	DestAttestation         DestinationKind = "attestation"
)

// Purpose enumerates the outbound action purpose/channel.
type Purpose string

const (
	PurposeRun          Purpose = "run"
	PurposeJudge        Purpose = "judge"
	PurposeReview       Purpose = "review"
	PurposeAnalyse      Purpose = "analyse"
	PurposeSync         Purpose = "sync"
	PurposeBackup       Purpose = "backup"
	PurposePublish      Purpose = "publish"
	PurposeExport       Purpose = "export"
	PurposePluginEvent  Purpose = "plugin_event"
	PurposePluginLLM    Purpose = "plugin_llm"
	PurposeProxyForward Purpose = "proxy_forward"
	PurposeContribute   Purpose = "contribute"
	PurposeFetchFeed    Purpose = "fetch_feed"
	PurposeAttest       Purpose = "attest"
)

// Decision is the four-valued egress policy outcome from docs/specs/06-security-matrix-and-redteam.md §1.
type Decision string

const (
	DecisionAllow               Decision = "ALLOW"
	DecisionAllowConsent        Decision = "ALLOW_CONSENT"
	DecisionRedactOrFailClosed  Decision = "REDACT_OR_FAIL_CLOSED"
	DecisionDeny                Decision = "DENY"
)

// Canonical error codes matching 02-design.md §13, 04-plugin-api.md, and 06-security-matrix-and-redteam.md.
const (
	CodeOK                    = "OK"
	CodeEgressDenied          = "EGRESS_DENIED"
	CodeShareableOnlyRequired = "SHAREABLE_ONLY_REQUIRED"
	CodeRedactionFailed       = "REDACTION_FAILED"
	CodeConsentRequired       = "CONSENT_REQUIRED"
	CodeSecretDetected        = "SECRET_DETECTED"
	CodeLoopbackBypassDenied            = "LOOPBACK_BYPASS_DENIED"
	CodePluginLLMOutsideReq             = "PLUGIN_LLM_OUTSIDE_REQUEST"
	CodeCaptureProxyForbidden           = "CAPTURE_PROXY_FORBIDDEN"
	CodeContributionDisabled            = "CONTRIBUTION_DISABLED"
	CodeCommunityFeedDisabled           = "COMMUNITY_FEED_DISABLED"
	CodePlaintextForbiddenInAttestation = "PLAINTEXT_FORBIDDEN_IN_ATTESTATION"
)

var (
	// ErrEgressDenied is returned whenever policy denies an outbound request.
	ErrEgressDenied = errors.New("egress denied")
	// ErrShareableOnlyRequired is returned for GitHub publish / tutorial export on non-shareable data (D-14, D-15).
	ErrShareableOnlyRequired = errors.New("shareable-only data class required")
	// ErrRedactionFailed is returned fail-closed when redactor is missing, errors, or rejects content (D-12, -32007).
	ErrRedactionFailed = errors.New("redaction failed (fail-closed, D-12)")
	// ErrConsentRequired is returned when ALLOW_CONSENT was evaluated without AuthorConfirmedConsent.
	ErrConsentRequired = errors.New("explicit author confirmation required")
	// ErrSecretDetected is returned when INF-15 detects a live credential pattern in outbound plaintext.
	ErrSecretDetected = errors.New("potential live secret detected in outbound payload (INF-15)")
	// ErrContributionDisabled is returned when opt-in contribution or attestation is disabled (default: OFF, D-24).
	ErrContributionDisabled = errors.New("opt-in contribution is disabled (default: OFF, D-24)")
	// ErrCommunityFeedDisabled is returned when opt-in community recommendation feed is disabled (default: OFF).
	ErrCommunityFeedDisabled = errors.New("opt-in community feed is disabled (default: OFF)")
	// ErrConsentPayloadMismatch is returned when outbound payload SHA-256 differs from the consented preview (RT-11).
	ErrConsentPayloadMismatch = errors.New("outbound payload SHA-256 does not match consented preview (RT-11)")
	// ErrPlaintextForbiddenInAttestation is returned when attestation receives a non-hash-only payload (F-56, D-26).
	ErrPlaintextForbiddenInAttestation = errors.New("attestation destination accepts hash-only commitments (F-56, D-26)")
)

// Request carries the full security context evaluated against the 27-row egress truth table.
type Request struct {
	Actor       string
	Target      string
	Destination string
	DestKind    DestinationKind
	Purpose     Purpose
	DataClass   store.DataClass

	// Context flags corresponding directly to the 27 rows of 06-security-matrix-and-redteam.md §1.
	SameProvider                  bool
	SameAuthMode                  bool
	TriggeredByEvent              bool
	LoopbackBypassAttempt         bool
	CloudRLSAllEnabled            bool
	PluginHasNetworkOrSyncedWrite bool
	PluginLocalOnlyGranted        bool
	PluginOutsideActiveRequest    bool
	CaptureSecretValid            bool
	CaptureHostAllowlisted        bool

	// Opt-in community / attestation flags (Rows 25-27; all strictly false by default).
	ContributionOptInEnabled    bool
	CommunityFeedOptInEnabled   bool
	ConsentPayloadSHA256        string
	AttestationHashOnlyVerified bool

	// Runtime enforcement flags.
	AuthorConfirmedConsent bool
	ContentType            string
	IsEncryptedArchive     bool
	SkipSecretScan         bool
}

// EvalResult captures the deterministic matrix row outcome and governing invariant.
type EvalResult struct {
	Row      int
	Decision Decision
	Code     string
	Rule     string
	Reason   string
}

// Evaluate deterministically maps Request onto the 27-row security truth table
// in docs/specs/06-security-matrix-and-redteam.md §1. Unknown inputs fail closed (DENY).
func Evaluate(req Request) EvalResult {
	switch req.DataClass {
	case store.ClassShareable, store.ClassRedacted, store.ClassLocalOnly:
	default:
		return EvalResult{
			Decision: DecisionDeny,
			Code:     CodeEgressDenied,
			Rule:     "fail-closed",
			Reason:   fmt.Sprintf("unknown data_class %q", req.DataClass),
		}
	}

	switch req.DestKind {
	case DestLoopbackModel:
		// Row 11: DNS rebind / 302 redirect on any loopback call -> DENY for all classes (D-10d).
		if req.LoopbackBypassAttempt {
			return EvalResult{
				Row:      11,
				Decision: DecisionDeny,
				Code:     CodeLoopbackBypassDenied,
				Rule:     "D-10d",
				Reason:   "loopback bypass attempt (DNS rebind or HTTP redirect)",
			}
		}
		if req.TriggeredByEvent && (req.Purpose == PurposeRun || req.Purpose == PurposeReview) {
			row := 2
			if req.Purpose == PurposeReview {
				row = 8
			}
			return EvalResult{
				Row:      row,
				Decision: DecisionDeny,
				Code:     CodeEgressDenied,
				Rule:     "D-10a,F-32",
				Reason:   "event-triggered run/review denied",
			}
		}
		switch req.Purpose {
		case PurposeJudge:
			// Row 6: loopback judge (dial-time verified, no redirects) -> ALLOW all classes.
			return EvalResult{Row: 6, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-10d", Reason: "loopback judge allowed"}
		case PurposeAnalyse:
			// Row 9: loopback analyse / F-23 (Ollama) -> ALLOW all classes.
			return EvalResult{Row: 9, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-10d,D-16", Reason: "loopback analysis allowed"}
		case PurposeRun:
			return EvalResult{Row: 1, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-10d", Reason: "author-started loopback run allowed"}
		case PurposeReview:
			return EvalResult{Row: 7, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-10d", Reason: "author-started loopback review allowed"}
		default:
			return denyUnknown(req)
		}

	case DestModelProvider:
		switch req.Purpose {
		case PurposeRun:
			// Row 2: event/plugin-triggered run -> DENY all classes.
			if req.TriggeredByEvent {
				return EvalResult{Row: 2, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "F-32,D-10e", Reason: "plugin/event-triggered model run denied"}
			}
			// Row 1: author-started run on target provider -> ALLOW all classes.
			return EvalResult{Row: 1, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-12,N-01", Reason: "author-started model run allowed"}

		case PurposeJudge:
			if req.SameProvider {
				if req.SameAuthMode {
					// Row 3: same provider + same auth_mode -> ALLOW all classes (cleaned trace only).
					return EvalResult{Row: 3, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-12", Reason: "same-provider same-auth judge allowed"}
				}
				// Row 4: same provider + different auth_mode -> shareable: ALLOW; redacted/local-only: ALLOW_CONSENT.
				if req.DataClass == store.ClassShareable {
					return EvalResult{Row: 4, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-09", Reason: "same-provider diff-auth judge allowed for shareable"}
				}
				return EvalResult{Row: 4, Decision: DecisionAllowConsent, Code: CodeConsentRequired, Rule: "D-10a,D-09", Reason: "cross-auth-mode judge requires author pre-run approval"}
			}
			// Row 5: cross-provider judge -> shareable: ALLOW, redacted: REDACT_OR_FAIL_CLOSED, local-only: DENY.
			switch req.DataClass {
			case store.ClassShareable:
				return EvalResult{Row: 5, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-12", Reason: "cross-provider judge allowed for shareable"}
			case store.ClassRedacted:
				return EvalResult{Row: 5, Decision: DecisionRedactOrFailClosed, Code: CodeOK, Rule: "D-10a,D-12", Reason: "cross-provider judge requires local redaction"}
			default:
				return EvalResult{Row: 5, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10a,D-12", Reason: "cross-provider judge denied for local-only"}
			}

		case PurposeReview:
			// Row 8: event/background-triggered review -> DENY all classes.
			if req.TriggeredByEvent {
				return EvalResult{Row: 8, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10a", Reason: "event-triggered review denied"}
			}
			// Row 7: author-started review -> ALLOW all classes.
			return EvalResult{Row: 7, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,F-18", Reason: "author-started review allowed"}

		case PurposeAnalyse:
			// Row 10: external model analysis / F-23 -> shareable: ALLOW, redacted: REDACT_OR_FAIL_CLOSED, local-only: DENY.
			switch req.DataClass {
			case store.ClassShareable:
				return EvalResult{Row: 10, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10a,D-12,N-02", Reason: "external analysis allowed for shareable"}
			case store.ClassRedacted:
				return EvalResult{Row: 10, Decision: DecisionRedactOrFailClosed, Code: CodeOK, Rule: "D-10a,D-12,N-02", Reason: "external analysis requires local redaction"}
			default:
				return EvalResult{Row: 10, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10a,D-12,N-02", Reason: "external analysis denied for local-only"}
			}

		default:
			return denyUnknown(req)
		}

	case DestCloud:
		if req.Purpose != PurposeSync {
			return denyUnknown(req)
		}
		// Row 13: RLS disabled on >= 1 table -> DENY all classes.
		if !req.CloudRLSAllEnabled {
			return EvalResult{Row: 13, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "02-design.md#15", Reason: "cloud sync denied: RLS not enabled on all 39 synced tables"}
		}
		// Row 12: RLS active on all 39 tables -> shareable: ALLOW, redacted: REDACT_OR_FAIL_CLOSED, local-only: DENY.
		switch req.DataClass {
		case store.ClassShareable:
			return EvalResult{Row: 12, Decision: DecisionAllow, Code: CodeOK, Rule: "D-07,D-10c,D-12", Reason: "cloud sync allowed for shareable"}
		case store.ClassRedacted:
			return EvalResult{Row: 12, Decision: DecisionRedactOrFailClosed, Code: CodeOK, Rule: "D-07,D-10c,D-12", Reason: "cloud sync requires local redaction"}
		default:
			return EvalResult{Row: 12, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-07,D-10c,D-12", Reason: "local-only data never leaves machine via cloud sync"}
		}

	case DestBackupLocal:
		if req.Purpose != PurposeBackup {
			return denyUnknown(req)
		}
		// D-10b: Backups MUST be locally age-encrypted archives (zero plaintext backups).
		if !req.IsEncryptedArchive {
			return EvalResult{Row: 14, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10b", Reason: "local backup requires age-encrypted archive (no plaintext backups)"}
		}
		// Row 14: local non-synced disk backup (age encrypted) -> ALLOW all classes.
		return EvalResult{Row: 14, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10b", Reason: "local non-synced encrypted backup allowed"}

	case DestBackupRemote:
		if req.Purpose != PurposeBackup {
			return denyUnknown(req)
		}
		if !req.IsEncryptedArchive {
			return EvalResult{Row: 15, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10b", Reason: "remote backup requires age-encrypted archive (no plaintext backups)"}
		}
		// Row 15: remote/synced backup -> shareable: ALLOW, redacted/local-only: ALLOW_CONSENT.
		if req.DataClass == store.ClassShareable {
			return EvalResult{Row: 15, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10b", Reason: "remote encrypted backup allowed for shareable"}
		}
		return EvalResult{Row: 15, Decision: DecisionAllowConsent, Code: CodeConsentRequired, Rule: "D-10b", Reason: "remote backup requires explicit consent and confirmed recovery code"}

	case DestBackupStoragePlugin:
		if req.Purpose != PurposeBackup {
			return denyUnknown(req)
		}
		if !req.IsEncryptedArchive {
			return EvalResult{Row: 16, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10b,D-10e", Reason: "storage plugin backup requires age-encrypted archive (zero plaintext)"}
		}
		// Row 16: backup storage plugin (age ciphertext only) -> shareable: ALLOW, redacted/local-only: ALLOW_CONSENT.
		if req.DataClass == store.ClassShareable {
			return EvalResult{Row: 16, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10b,D-10e", Reason: "storage plugin ciphertext backup allowed for shareable"}
		}
		return EvalResult{Row: 16, Decision: DecisionAllowConsent, Code: CodeConsentRequired, Rule: "D-10b,D-10e", Reason: "storage plugin ciphertext backup requires D-10b consent"}

	case DestGitHub:
		if req.Purpose != PurposePublish {
			return denyUnknown(req)
		}
		// Row 17: GitHub publish -> shareable ONLY (narrowing D-12: redaction breaks content hash).
		if req.DataClass == store.ClassShareable {
			return EvalResult{Row: 17, Decision: DecisionAllow, Code: CodeOK, Rule: "D-14", Reason: "github publish allowed for shareable"}
		}
		return EvalResult{Row: 17, Decision: DecisionDeny, Code: CodeShareableOnlyRequired, Rule: "D-14", Reason: "github publish requires shareable class across version and all cited objects"}

	case DestExportLocal:
		if req.Purpose != PurposeExport {
			return denyUnknown(req)
		}
		// Row 18: local non-synced export -> ALLOW all classes.
		return EvalResult{Row: 18, Decision: DecisionAllow, Code: CodeOK, Rule: "D-12,D-14", Reason: "local non-synced export allowed"}

	case DestExportShare:
		if req.Purpose != PurposeExport {
			return denyUnknown(req)
		}
		// Row 19: synced or sharing export -> shareable: ALLOW, redacted: REDACT_OR_FAIL_CLOSED, local-only: DENY.
		switch req.DataClass {
		case store.ClassShareable:
			return EvalResult{Row: 19, Decision: DecisionAllow, Code: CodeOK, Rule: "D-12", Reason: "shared export allowed for shareable"}
		case store.ClassRedacted:
			return EvalResult{Row: 19, Decision: DecisionRedactOrFailClosed, Code: CodeOK, Rule: "D-12", Reason: "shared export requires local redaction"}
		default:
			return EvalResult{Row: 19, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-12", Reason: "shared export denied for local-only"}
		}

	case DestExportTutorial:
		if req.Purpose != PurposeExport {
			return denyUnknown(req)
		}
		// Row 20: tutorial step export (F-46) -> shareable ONLY.
		if req.DataClass == store.ClassShareable {
			return EvalResult{Row: 20, Decision: DecisionAllow, Code: CodeOK, Rule: "D-15", Reason: "tutorial step export allowed for shareable"}
		}
		return EvalResult{Row: 20, Decision: DecisionDeny, Code: CodeShareableOnlyRequired, Rule: "D-15", Reason: "tutorial export requires shareable class across all cited objects"}

	case DestPlugin:
		switch req.Purpose {
		case PurposePluginLLM:
			// Row 23: DestPlugin + PurposePluginLLM is ALWAYS denied fail-closed.
			// Outside an active request -> -32006 (Row 23).
			// Inside an active request, host/requestLlmCall MUST dispatch through host-derived
			// (DestModelProvider|DestLoopbackModel, PurposeJudge|PurposeReview|PurposeAnalyse)
			// so D-10a/D-10d/D-12 policies (Rows 3-11) can never be bypassed.
			if req.PluginOutsideActiveRequest {
				return EvalResult{Row: 23, Decision: DecisionDeny, Code: CodePluginLLMOutsideReq, Rule: "D-10e", Reason: "host/requestLlmCall denied outside active request (-32006)"}
			}
			return EvalResult{Row: 23, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10a,D-10e", Reason: "active-request plugin LLM calls must dispatch via host-derived model destination and purpose (Rows 3-11)"}

		case PurposePluginEvent:
			// Row 22: plugin with network=true OR synced-write -> shareable: ALLOW, redacted: REDACT_OR_FAIL_CLOSED, local-only: DENY.
			if req.PluginHasNetworkOrSyncedWrite {
				switch req.DataClass {
				case store.ClassShareable:
					return EvalResult{Row: 22, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10e,D-12", Reason: "networked plugin allowed for shareable"}
				case store.ClassRedacted:
					return EvalResult{Row: 22, Decision: DecisionRedactOrFailClosed, Code: CodeOK, Rule: "D-10e,D-12", Reason: "networked plugin requires local redaction"}
				default:
					return EvalResult{Row: 22, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10e,D-12", Reason: "networked/synced-write plugin denied for local-only"}
				}
			}
			// Row 21: no-net, no-synced-write plugin -> ALLOW (for local-only, requires explicit local-only grant).
			if req.DataClass == store.ClassLocalOnly && !req.PluginLocalOnlyGranted {
				return EvalResult{Row: 21, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "D-10e", Reason: "plugin lacks explicit local-only capability grant"}
			}
			return EvalResult{Row: 21, Decision: DecisionAllow, Code: CodeOK, Rule: "D-10e,D-12", Reason: "sandboxed no-net plugin event allowed"}

		default:
			return denyUnknown(req)
		}

	case DestCaptureProxy:
		if req.Purpose != PurposeProxyForward {
			return denyUnknown(req)
		}
		// Row 24: capture proxy with unknown secret OR non-allowlisted host -> DENY (403) for all classes.
		if !req.CaptureSecretValid || !req.CaptureHostAllowlisted {
			return EvalResult{Row: 24, Decision: DecisionDeny, Code: CodeCaptureProxyForbidden, Rule: "N-01,N-10,D-18", Reason: "capture proxy rejected unknown secret or non-allowlisted host (403)"}
		}
		return EvalResult{Row: 24, Decision: DecisionAllow, Code: CodeOK, Rule: "N-01,D-18", Reason: "allowlisted capture proxy forwarding permitted"}

	case DestContribution:
		if req.Purpose != PurposeContribute {
			return denyUnknown(req)
		}
		// Row 25: opt-in community contribution (default OFF, F-53, D-24, RT-11).
		if !req.ContributionOptInEnabled {
			return EvalResult{Row: 25, Decision: DecisionDeny, Code: CodeContributionDisabled, Rule: "F-53,D-24,N-01", Reason: "opt-in user contribution is disabled by default"}
		}
		switch req.DataClass {
		case store.ClassLocalOnly:
			return EvalResult{Row: 25, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "F-53,D-10c,D-24,N-01", Reason: "local-only data is unconditionally forbidden from community contribution"}
		case store.ClassRedacted:
			return EvalResult{Row: 25, Decision: DecisionRedactOrFailClosed, Code: CodeOK, Rule: "F-53,D-12,D-24", Reason: "redacted contribution requires fail-closed local redaction and explicit author consent"}
		default:
			return EvalResult{Row: 25, Decision: DecisionAllowConsent, Code: CodeConsentRequired, Rule: "F-53,D-24", Reason: "shareable contribution requires explicit per-submission preview and consent"}
		}

	case DestCommunityFeed:
		if req.Purpose != PurposeFetchFeed {
			return denyUnknown(req)
		}
		// Row 26: read-only opt-in community recommendation feed (default OFF, F-55, N-01, N-02).
		if !req.CommunityFeedOptInEnabled {
			return EvalResult{Row: 26, Decision: DecisionDeny, Code: CodeCommunityFeedDisabled, Rule: "F-55,N-01", Reason: "opt-in community feed is disabled by default"}
		}
		return EvalResult{Row: 26, Decision: DecisionAllowConsent, Code: CodeConsentRequired, Rule: "F-55,N-01,N-02", Reason: "read-only community recommendation feed requires explicit opt-in consent"}

	case DestAttestation:
		if req.Purpose != PurposeAttest {
			return denyUnknown(req)
		}
		// Row 27: hash-only opt-in attestation (default OFF, F-56, D-24, D-26).
		if !req.ContributionOptInEnabled {
			return EvalResult{Row: 27, Decision: DecisionDeny, Code: CodeContributionDisabled, Rule: "F-56,D-24,D-26", Reason: "opt-in attestation is disabled by default"}
		}
		if req.DataClass == store.ClassLocalOnly {
			return EvalResult{Row: 27, Decision: DecisionDeny, Code: CodeEgressDenied, Rule: "F-56,D-10c,D-26", Reason: "local-only data cannot leave device for attestation"}
		}
		if !req.AttestationHashOnlyVerified {
			return EvalResult{Row: 27, Decision: DecisionDeny, Code: CodePlaintextForbiddenInAttestation, Rule: "F-56,D-26", Reason: "attestation payload must be verified hash-only commitment"}
		}
		return EvalResult{Row: 27, Decision: DecisionAllowConsent, Code: CodeConsentRequired, Rule: "F-56,D-26", Reason: "hash-only attestation requires explicit author consent"}

	default:
		return denyUnknown(req)
	}
}

func denyUnknown(req Request) EvalResult {
	return EvalResult{
		Decision: DecisionDeny,
		Code:     CodeEgressDenied,
		Rule:     "fail-closed",
		Reason:   fmt.Sprintf("unsupported egress pair (%s, %s)", req.DestKind, req.Purpose),
	}
}

// AuditRecorder is satisfied by *store.Store for mandatory machine-local audit logging (N-01).
type AuditRecorder interface {
	AppendAudit(ctx context.Context, e store.AuditEntry) (store.AuditEntry, error)
}

// Redactor runs local fail-closed redaction (network=false, llmCalls=false) per D-12.
type Redactor interface {
	Redact(ctx context.Context, contentType string, payload []byte) ([]byte, error)
}

// Gate enforces Evaluate(), fail-closed D-12 redaction, INF-15 secret scanning,
// D-10d loopback HTTP isolation, mandatory audit logging, and optional security alert hooks on every call.
type Gate struct {
	Audit          AuditRecorder
	Redactor       Redactor
	LoopbackClient *http.Client
	// AlertSink is an optional callback (e.g. WebSocket security.alert publisher per 05-api-contract.md §5)
	// invoked whenever an outbound request is denied, blocked by INF-15 secret scan, fails closed on
	// D-12 redaction, or violates D-10d loopback isolation. Messages NEVER include raw secret bytes (N-08).
	AlertSink func(code, message string, auditSeq int64)
}

// NewGate constructs an egress Gate wired to an AuditRecorder, optional Redactor, and loopback client.
func NewGate(audit AuditRecorder, redactor Redactor, resolver LoopbackResolver) *Gate {
	return &Gate{
		Audit:          audit,
		Redactor:       redactor,
		LoopbackClient: NewLoopbackHTTPClient(0, resolver),
	}
}

// PreparedTransfer holds the approved (and possibly redacted) bytes plus the recorded audit entry metadata.
type PreparedTransfer struct {
	Eval     EvalResult
	Payload  []byte
	Redacted bool
	AuditID  string
	AuditSeq int64
}

// Prepare evaluates policy, enforces consent, runs fail-closed redaction when required (D-12),
// scans outbound plaintext for live secrets (INF-15), and ALWAYS appends a machine-local audit row (N-01).
// Any denial invokes AlertSink (when non-nil) without ever leaking secret content.
func (g *Gate) Prepare(ctx context.Context, req Request, payload []byte) (PreparedTransfer, error) {
	ev := Evaluate(req)
	out := payload
	redacted := false

	switch ev.Decision {
	case DecisionDeny:
		auditID, auditSeq := g.recordAudit(ctx, req, "deny:"+ev.Code)
		g.emitAlert(ev.Code, fmt.Sprintf("egress denied (%s): %s", ev.Code, ev.Reason), auditSeq)
		switch ev.Code {
		case CodeShareableOnlyRequired:
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: %s", ErrShareableOnlyRequired, ev.Reason)
		case CodeContributionDisabled:
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: %s", ErrContributionDisabled, ev.Reason)
		case CodeCommunityFeedDisabled:
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: %s", ErrCommunityFeedDisabled, ev.Reason)
		case CodePlaintextForbiddenInAttestation:
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: %s", ErrPlaintextForbiddenInAttestation, ev.Reason)
		default:
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w (%s): %s", ErrEgressDenied, ev.Code, ev.Reason)
		}

	case DecisionAllowConsent:
		if !req.AuthorConfirmedConsent {
			auditID, auditSeq := g.recordAudit(ctx, req, "deny:"+CodeConsentRequired)
			g.emitAlert(CodeConsentRequired, fmt.Sprintf("explicit author confirmation required (%s): %s", CodeConsentRequired, ev.Reason), auditSeq)
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: %s", ErrConsentRequired, ev.Reason)
		}

	case DecisionRedactOrFailClosed:
		if g.Redactor == nil {
			auditID, auditSeq := g.recordAudit(ctx, req, "deny:"+CodeRedactionFailed+":no_redactor")
			g.emitAlert(CodeRedactionFailed, "redaction failed (fail-closed, D-12): no local redactor plugin configured", auditSeq)
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: no local redactor plugin configured", ErrRedactionFailed)
		}
		redactedBytes, err := g.Redactor.Redact(ctx, req.ContentType, payload)
		if err != nil {
			auditID, auditSeq := g.recordAudit(ctx, req, "deny:"+CodeRedactionFailed)
			g.emitAlert(CodeRedactionFailed, "redaction failed (fail-closed, D-12): local redactor rejected payload", auditSeq)
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: %v", ErrRedactionFailed, err)
		}
		out = redactedBytes
		redacted = true

	case DecisionAllow:
		// Permitted; proceed to consent binding & INF-15 secret scan.

	default:
		auditID, auditSeq := g.recordAudit(ctx, req, "deny:unknown_decision")
		g.emitAlert(CodeEgressDenied, fmt.Sprintf("egress denied: unexpected decision %q", ev.Decision), auditSeq)
		return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: unexpected decision %q", ErrEgressDenied, ev.Decision)
	}

	// Row 25 (F-53, D-24, RT-11): DestContribution ALWAYS requires explicit per-submission
	// author confirmation, including on redacted payloads after local D-12 redaction succeeds.
	if req.DestKind == DestContribution && !req.AuthorConfirmedConsent {
		auditID, auditSeq := g.recordAudit(ctx, req, "deny:"+CodeConsentRequired)
		g.emitAlert(CodeConsentRequired, fmt.Sprintf("explicit author confirmation required (%s): %s", CodeConsentRequired, ev.Reason), auditSeq)
		return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: %s", ErrConsentRequired, ev.Reason)
	}

	// RT-11 bait-and-switch defense: when ConsentPayloadSHA256 is supplied, verify that the
	// final outbound payload (after any D-12 redaction) matches the exact consented preview digest.
	if req.ConsentPayloadSHA256 != "" {
		expectedDigest := strings.ToLower(strings.TrimSpace(req.ConsentPayloadSHA256))
		sum := sha256.Sum256(out)
		actualDigest := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(actualDigest), []byte(expectedDigest)) != 1 {
			auditID, auditSeq := g.recordAudit(ctx, req, "deny:"+CodeConsentRequired+":payload_mismatch")
			g.emitAlert(CodeConsentRequired, "outbound payload SHA-256 does not match consented preview (RT-11)", auditSeq)
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: final outbound payload digest differs from consented preview", ErrConsentPayloadMismatch)
		}
	}

	// INF-15: deterministic pre-flight scan for live credential patterns on non-encrypted payloads.
	// DestContribution ALWAYS enforces INF-15 on the final outbound payload.
	mustScan := req.DestKind == DestContribution || (!req.IsEncryptedArchive && !req.SkipSecretScan)
	if mustScan && len(out) > 0 {
		if findings := ScanSecrets(out); len(findings) > 0 {
			ruleIDs := uniqueRuleIDs(findings)
			auditID, auditSeq := g.recordAudit(ctx, req, "deny:"+CodeSecretDetected+":"+strings.Join(ruleIDs, ","))
			g.emitAlert(CodeSecretDetected, fmt.Sprintf("potential live secret detected in outbound payload (INF-15): matched rules [%s]", strings.Join(ruleIDs, ", ")), auditSeq)
			return PreparedTransfer{Eval: ev, AuditID: auditID, AuditSeq: auditSeq}, fmt.Errorf("%w: matched rules [%s]", ErrSecretDetected, strings.Join(ruleIDs, ", "))
		}
	}

	outcome := "allow"
	if redacted && req.DestKind == DestContribution {
		outcome = "allow_redacted_consent"
	} else if redacted {
		outcome = "allow_redacted"
	} else if ev.Decision == DecisionAllowConsent {
		outcome = "allow_consent"
	}
	auditID, auditSeq := g.recordAudit(ctx, req, outcome+":"+ev.Rule)
	return PreparedTransfer{
		Eval:     ev,
		Payload:  out,
		Redacted: redacted,
		AuditID:  auditID,
		AuditSeq: auditSeq,
	}, nil
}

// DoLoopbackHTTP executes a loopback-only HTTP request (D-10d, RT-10) after egress policy checks.
// Any non-loopback IP resolution or 3xx redirect is rejected, logged in the audit trail as Row 11,
// and reported to AlertSink when configured.
func (g *Gate) DoLoopbackHTTP(ctx context.Context, req Request, httpReq *http.Request) (*http.Response, error) {
	req.DestKind = DestLoopbackModel
	if httpReq == nil || httpReq.URL == nil {
		req.LoopbackBypassAttempt = true
		_, err := g.Prepare(ctx, req, nil)
		return nil, err
	}
	if err := ValidateLoopbackEndpoint(httpReq.URL.String()); err != nil {
		req.LoopbackBypassAttempt = true
		_, _ = g.Prepare(ctx, req, nil)
		return nil, err
	}
	// Evaluate policy before dialing; record allow audit ONLY if dial+response succeeds without loopback bypass.
	ev := Evaluate(req)
	if ev.Decision != DecisionAllow {
		_, err := g.Prepare(ctx, req, nil)
		return nil, err
	}
	client := g.LoopbackClient
	if client == nil {
		client = NewLoopbackHTTPClient(0, nil)
	}
	resp, err := client.Do(httpReq.WithContext(ctx))
	if err != nil {
		if errors.Is(err, ErrNonLoopbackAddress) || errors.Is(err, ErrRedirectRefused) {
			_, auditSeq := g.recordAudit(ctx, req, "deny:"+CodeLoopbackBypassDenied)
			msg := "loopback request resolved to non-loopback address (D-10d)"
			if errors.Is(err, ErrRedirectRefused) {
				msg = "HTTP redirect refused on loopback client (D-10d)"
			}
			g.emitAlert(CodeLoopbackBypassDenied, msg, auditSeq)
		}
		return nil, err
	}
	_, _ = g.recordAudit(ctx, req, "allow:"+ev.Rule)
	return resp, nil
}

func (g *Gate) emitAlert(code, message string, auditSeq int64) {
	if g.AlertSink == nil {
		return
	}
	g.AlertSink(code, message, auditSeq)
}

func (g *Gate) recordAudit(ctx context.Context, req Request, outcome string) (string, int64) {
	if g.Audit == nil {
		return "", 0
	}
	actor := req.Actor
	if actor == "" {
		actor = "host"
	}
	dest := req.Destination
	if dest == "" {
		dest = string(req.DestKind)
	}
	entry, err := g.Audit.AppendAudit(ctx, store.AuditEntry{
		Actor:       actor,
		Action:      fmt.Sprintf("egress.%s", req.Purpose),
		Target:      req.Target,
		Destination: dest,
		DataClass:   string(req.DataClass),
		Outcome:     outcome,
	})
	if err != nil {
		return "", 0
	}
	return entry.ID, entry.Seq
}

func uniqueRuleIDs(findings []SecretFinding) []string {
	seen := make(map[string]struct{}, len(findings))
	var ids []string
	for _, f := range findings {
		if _, ok := seen[f.RuleID]; ok {
			continue
		}
		seen[f.RuleID] = struct{}{}
		ids = append(ids, f.RuleID)
	}
	return ids
}
