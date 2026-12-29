package plugins

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// MaxDriveBrokerCallsPerRequest caps host/storageDriveRequest calls per active storage/* invocation (-32009).
	MaxDriveBrokerCallsPerRequest = 8
)

// StorageDriveBrokerRequest carries a host-brokered Google Drive operation initiated by an active
// storage plugin over reverse-RPC "host/storageDriveRequest" (F-52, D-23, N-08, D-10b).
// Host-derived identity, data class, and consent fields are excluded from JSON unmarshaling so
// plugins can never spoof authorization metadata.
type StorageDriveBrokerRequest struct {
	Actor            string          `json:"-"`
	PluginID         string          `json:"-"`
	DataClass        store.DataClass `json:"-"`
	ConsentConfirmed bool            `json:"-"`
	Operation        string          `json:"operation"` // "upload" | "list" | "download"
	ArchivePath      string          `json:"archivePath,omitempty"`
	ManifestHash     string          `json:"manifestHash,omitempty"`
	FileName         string          `json:"fileName,omitempty"`
	RemoteRef        string          `json:"remoteRef,omitempty"`
	DestPath         string          `json:"destPath,omitempty"`
	FolderID         string          `json:"folderId,omitempty"`
}

// StorageDriveBrokerResponse returns strictly non-secret metadata from a host-brokered Drive call.
type StorageDriveBrokerResponse struct {
	RemoteRef        string            `json:"remoteRef,omitempty"`
	FileID           string            `json:"fileId,omitempty"`
	BytesTransferred int64             `json:"bytesTransferred,omitempty"`
	ManifestHash     string            `json:"manifestHash,omitempty"`
	BytesVerified    bool              `json:"bytesVerified,omitempty"`
	Snapshots        []StorageSnapshot `json:"snapshots,omitempty"`
}

// StorageDriveBroker is the narrow consumer interface for host-brokered Google Drive backup storage (F-52, D-23).
// OAuth2 credentials stay strictly inside OS Keychain and host Go memory — plugins never receive tokens (N-08).
type StorageDriveBroker interface {
	HandleDriveRequest(ctx context.Context, req StorageDriveBrokerRequest) (StorageDriveBrokerResponse, error)
}

func isActiveStorageMethod(method string) bool {
	switch method {
	case "storage/push", "storage/pull", "storage/list":
		return true
	default:
		return false
	}
}

func storageScopePathMatches(requested, allowed string) bool {
	reqClean := strings.TrimSpace(requested)
	allowClean := strings.TrimSpace(allowed)
	if reqClean == "" || allowClean == "" {
		return false
	}
	return filepath.Clean(reqClean) == filepath.Clean(allowClean)
}

var (
	driveBearerTokenRe = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/-]+=*`)
	driveSecretKVRe    = regexp.MustCompile(`(?i)(access_token|refresh_token|client_secret|authorization)\s*[:=]\s*["']?[^\s"',}&]+["']?`)
	driveGoogleTokRe   = regexp.MustCompile(`\bya29\.[A-Za-z0-9._-]+\b`)
)

// sanitizeDriveBrokerErrorMessage ensures error messages relayed over JSON-RPC to a plugin
// never echo Bearer tokens, OAuth refresh tokens, or client secrets (N-08).
func sanitizeDriveBrokerErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	msg = driveBearerTokenRe.ReplaceAllString(msg, "Bearer [REDACTED]")
	msg = driveSecretKVRe.ReplaceAllString(msg, "$1=[REDACTED]")
	msg = driveGoogleTokRe.ReplaceAllString(msg, "[REDACTED]")
	return msg
}
