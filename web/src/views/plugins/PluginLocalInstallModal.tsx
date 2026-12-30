import React, { useEffect, useState } from "react";

export const COMMIT_SHA_RE = /^[0-9a-f]{40}$/;

export type PluginScanInputValidation =
  | {
      ok: true;
      payload: {
        localPath?: string;
        gitUrl?: string;
        commitSha?: string;
      };
    }
  | {
      ok: false;
      error: string;
    };

export function validatePluginScanInput(
  sourcePath: string,
  commitSha: string,
): PluginScanInputValidation {
  const trimmedSource = sourcePath.trim();
  const trimmedSha = commitSha.trim();
  if (!trimmedSource) {
    return {
      ok: false,
      error:
        "Please enter a local plugin directory path or pinned Git repository URL.",
    };
  }
  if (trimmedSource.includes("://") || trimmedSource.startsWith("git@")) {
    if (!COMMIT_SHA_RE.test(trimmedSha)) {
      return {
        ok: false,
        error:
          "UNPINNED_GIT_URL: External Git plugins MUST specify an exact 40-hex commit SHA (D-17).",
      };
    }
    return {
      ok: true,
      payload: {
        gitUrl: trimmedSource,
        commitSha: trimmedSha,
      },
    };
  }
  return {
    ok: true,
    payload: {
      localPath: trimmedSource,
    },
  };
}

export interface PluginLocalInstallModalProps {
  open: boolean;
  onClose: () => void;
  onScanSource: (input: {
    localPath?: string;
    gitUrl?: string;
    commitSha?: string;
  }) => Promise<void>;
  initialSourcePath?: string;
}

export const PluginLocalInstallModal: React.FC<
  PluginLocalInstallModalProps
> = ({
  open,
  onClose,
  onScanSource,
  initialSourcePath = "examples/plugins/linter-python",
}) => {
  const [sourcePath, setSourcePath] = useState(initialSourcePath);
  const [commitSha, setCommitSha] = useState("");
  const [scanError, setScanError] = useState<string | null>(null);
  const [scanBusy, setScanBusy] = useState(false);

  useEffect(() => {
    if (!open) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !scanBusy) {
        onClose();
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [open, onClose, scanBusy]);

  if (!open) return null;

  const isGitUrl =
    sourcePath.trim().includes("://") || sourcePath.trim().startsWith("git@");

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const validation = validatePluginScanInput(sourcePath, commitSha);
    if (!validation.ok) {
      setScanError(validation.error);
      return;
    }
    setScanError(null);
    setScanBusy(true);
    try {
      await onScanSource(validation.payload);
      onClose();
    } catch (err) {
      setScanError(
        err instanceof Error ? err.message : "Static Guard scan failed.",
      );
    } finally {
      setScanBusy(false);
    }
  };

  return (
    <div
      className="modal-backdrop"
      data-testid="vsc-local-install-modal"
      role="presentation"
      onClick={(e) => {
        if (e.target === e.currentTarget && !scanBusy) {
          onClose();
        }
      }}
    >
      <div
        className="modal-panel modal-panel-sm"
        role="dialog"
        aria-modal="true"
        aria-labelledby="vsc-local-install-modal-title"
      >
        <div className="stage-header">
          <h3 id="vsc-local-install-modal-title" className="type-heading">
            Scan Local Folder or Pinned Git Plugin
          </h3>
          <button
            type="button"
            className="explorer-close-btn"
            aria-label="Close local plugin install dialog"
            disabled={scanBusy}
            onClick={onClose}
          >
            ×
          </button>
        </div>

        <form onSubmit={(e) => void handleSubmit(e)}>
          <div className="modal-body">
            <p className="prose">
              Run the 3-Layer Static Install Guard on a local plugin folder or a
              Git repository pinned to an exact 40-hex commit SHA (
              <span className="mono">D-17</span>).
            </p>

            <div className="stack-sm">
              <label
                htmlFor="vsc-local-plugin-source"
                className="type-micro secondary"
              >
                Local Directory Path or Git Repository URL
              </label>
              <input
                id="vsc-local-plugin-source"
                type="text"
                className="input-control mono"
                aria-label="Plugin local path or Git repository"
                placeholder="examples/plugins/linter-python or https://github.com/org/plugin.git"
                value={sourcePath}
                onChange={(e) => setSourcePath(e.target.value)}
              />
            </div>

            <div className="stack-sm">
              <label
                htmlFor="vsc-local-plugin-sha"
                className="type-micro secondary"
              >
                Pinned 40-Hex Commit SHA{" "}
                {isGitUrl ? "(Required for Git URL)" : "(Optional for local)"}
              </label>
              <input
                id="vsc-local-plugin-sha"
                type="text"
                className="input-control mono"
                aria-label="40-hex pinned commit SHA"
                placeholder="40-hex commit SHA (e.g. 8a4f21c90e1d3b5a7c8e9f0a1b2c3d4e5f6a7b8c)"
                value={commitSha}
                onChange={(e) => setCommitSha(e.target.value)}
              />
            </div>

            {scanError && (
              <div
                className="banner-notice fail"
                data-testid="vsc-local-install-error"
              >
                {scanError}
              </div>
            )}
          </div>

          <div className="modal-footer">
            <button
              type="button"
              className="btn"
              disabled={scanBusy}
              onClick={onClose}
            >
              <span>Cancel</span>
            </button>
            <button
              type="submit"
              className="btn btn-primary"
              data-testid="vsc-run-static-scan-btn"
              disabled={scanBusy}
            >
              <span>
                {scanBusy ? "Scanning..." : "Run 3-Layer Security Scan"}
              </span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
