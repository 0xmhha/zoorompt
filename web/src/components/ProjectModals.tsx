import React, { useState } from "react";
import type {
  DataClass,
  FixSecurityFindingDTO,
  ProjectDTO,
  StructuralDiagnosticDTO,
} from "../api/schemas";

export interface PendingConsentPrompt {
  kind: "class_elevation" | "remote_backup" | "security_findings";
  title: string;
  message: string;
  details?: Record<string, unknown>;
  securityFindings?: FixSecurityFindingDTO[];
  confirmLabel: string;
  onConfirm: () => Promise<void> | void;
}

export interface ConfirmConsentModalProps {
  prompt: PendingConsentPrompt | null;
  busy?: boolean;
  onCancel: () => void;
}

export const ConfirmConsentModal: React.FC<ConfirmConsentModalProps> = ({
  prompt,
  busy = false,
  onCancel,
}) => {
  if (!prompt) return null;

  const affectedProjects = Array.isArray(prompt.details?.affectedProjects)
    ? (prompt.details?.affectedProjects as ProjectDTO[])
    : [];
  const currentClass =
    typeof prompt.details?.currentClass === "string"
      ? prompt.details.currentClass
      : undefined;
  const newClass =
    typeof prompt.details?.newClass === "string"
      ? prompt.details.newClass
      : undefined;

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label={prompt.title}
      data-testid="confirm-consent-modal"
    >
      <div className="modal-panel-sm">
        <div className="stage-header">
          <h2 className="type-heading">{prompt.title}</h2>
          <button
            type="button"
            className="btn btn-sm"
            disabled={busy}
            onClick={onCancel}
          >
            <span>Cancel</span>
          </button>
        </div>

        <div className="modal-body">
          <div
            className={`banner-notice ${
              prompt.kind === "security_findings" ? "fail" : "warn"
            }`}
          >
            {prompt.message}
          </div>

          {prompt.kind === "class_elevation" && (currentClass || newClass) && (
            <div className="kv-grid">
              <span className="kv-key">Current Class</span>
              <span className="kv-val mono">{currentClass ?? "unknown"}</span>
              <span className="kv-key">Elevated Class</span>
              <span className="kv-val mono">{newClass ?? "unknown"}</span>
            </div>
          )}

          {affectedProjects.length > 0 && (
            <div className="stack-sm">
              <span className="type-micro muted">
                Affected Projects ({affectedProjects.length})
              </span>
              {affectedProjects.map((p) => (
                <div key={p.id} className="row-between type-micro mono">
                  <span>{p.name}</span>
                  <span>{p.dataClass}</span>
                </div>
              ))}
            </div>
          )}

          {prompt.securityFindings && prompt.securityFindings.length > 0 && (
            <div className="stack-sm">
              <span className="type-micro muted">
                Static Security Findings ({prompt.securityFindings.length}, N-11)
              </span>
              {prompt.securityFindings.map((sf, idx) => (
                <div key={idx} className="hairline-row stack-sm">
                  <div className="row-between mono type-micro">
                    <strong>
                      [{sf.severity}] {sf.rule}
                    </strong>
                    <span>
                      {sf.file}:{sf.line}
                    </span>
                  </div>
                  <p className="prose">{sf.detail}</p>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="modal-footer">
          <button
            type="button"
            className="btn"
            disabled={busy}
            onClick={onCancel}
          >
            <span>Cancel</span>
          </button>
          <button
            type="button"
            className="btn btn-primary"
            disabled={busy}
            onClick={() => void prompt.onConfirm()}
          >
            <span>{busy ? "Confirming..." : prompt.confirmLabel}</span>
          </button>
        </div>
      </div>
    </div>
  );
};

export interface CreateProjectModalProps {
  open: boolean;
  busy?: boolean;
  error?: string | null;
  onClose: () => void;
  onCreate: (input: { name: string; dataClass: DataClass }) => Promise<void>;
}

export const CreateProjectModal: React.FC<CreateProjectModalProps> = ({
  open,
  busy = false,
  error = null,
  onClose,
  onCreate,
}) => {
  const [name, setName] = useState("");
  const [dataClass, setDataClass] = useState<DataClass>("local-only");

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed) return;
    await onCreate({ name: trimmed, dataClass });
  };

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Create new project"
      data-testid="create-project-modal"
    >
      <div className="modal-panel-sm">
        <div className="stage-header">
          <h2 className="type-heading">New Prompt / Skill Project</h2>
          <button
            type="button"
            className="btn btn-sm"
            disabled={busy}
            onClick={onClose}
          >
            <span>Close</span>
          </button>
        </div>

        <form onSubmit={(e) => void handleSubmit(e)}>
          <div className="modal-body">
            <label className="stack-sm">
              <span className="type-micro muted">Project Name</span>
              <input
                autoFocus
                type="text"
                className="input-control"
                placeholder="e.g. chart-skill-workbench"
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </label>

            <label className="stack-sm">
              <span className="type-micro muted">
                Data Sensitivity Class (N-02 · immutable floor)
              </span>
              <select
                className="select-control mono"
                value={dataClass}
                onChange={(e) => setDataClass(e.target.value as DataClass)}
              >
                <option value="local-only">
                  local-only (strictly stays on this machine; Ollama local analysis)
                </option>
                <option value="redacted">
                  redacted (requires local redactor plugin before any external share)
                </option>
                <option value="shareable">
                  shareable (eligible for GitHub releases, HTML reports &amp; tutorials)
                </option>
              </select>
            </label>

            {error && <div className="banner-notice fail">{error}</div>}
          </div>

          <div className="modal-footer">
            <button
              type="button"
              className="btn"
              disabled={busy}
              onClick={onClose}
            >
              <span>Cancel</span>
            </button>
            <button
              type="submit"
              className="btn btn-primary"
              disabled={busy || name.trim().length === 0}
            >
              <span>{busy ? "Creating..." : "Create Project"}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};

export interface ImportVersionModalProps {
  open: boolean;
  projectName: string;
  parentVersionId: string | null;
  busy?: boolean;
  error?: string | null;
  lastDiagnostics?: StructuralDiagnosticDTO[];
  lastExcludedPaths?: string[];
  onClose: () => void;
  onImport: (input: {
    localPath?: string;
    label: string;
    kind: "file" | "skill" | "plugin";
    files?: { path: string; content: string }[];
  }) => Promise<void>;
}

export const ImportVersionModal: React.FC<ImportVersionModalProps> = ({
  open,
  projectName,
  parentVersionId,
  busy = false,
  error = null,
  lastDiagnostics = [],
  lastExcludedPaths = [],
  onClose,
  onImport,
}) => {
  const [sourceMode, setSourceMode] = useState<"disk" | "inline">("disk");
  const [localPath, setLocalPath] = useState("");
  const [label, setLabel] = useState("v1-import");
  const [kind, setKind] = useState<"file" | "skill" | "plugin">("skill");
  const [inlinePath, setInlinePath] = useState("SKILL.md");
  const [inlineContent, setInlineContent] = useState(
    "---\nname: my-skill\ndescription: Describe your skill\n---\n\n## Rules\n- Be explicit and direct.\n",
  );

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (sourceMode === "disk") {
      if (!localPath.trim()) return;
      await onImport({
        localPath: localPath.trim(),
        label: label.trim() || "import",
        kind,
      });
    } else {
      if (!inlinePath.trim()) return;
      await onImport({
        label: label.trim() || "import",
        kind,
        files: [{ path: inlinePath.trim(), content: inlineContent }],
      });
    }
  };

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Import immutable prompt version"
      data-testid="import-version-modal"
    >
      <div className="modal-panel-sm">
        <div className="stage-header">
          <div className="stage-header-group">
            <h2 className="type-heading">Import Version into {projectName}</h2>
            <span className="type-micro mono muted">F-01 · F-37 preflight</span>
          </div>
          <button
            type="button"
            className="btn btn-sm"
            disabled={busy}
            onClick={onClose}
          >
            <span>Close</span>
          </button>
        </div>

        <form onSubmit={(e) => void handleSubmit(e)}>
          <div className="modal-body">
            <div className="row-inline">
              <button
                type="button"
                className={`filter-chip${sourceMode === "disk" ? " active" : ""}`}
                onClick={() => setSourceMode("disk")}
              >
                Local Disk Path
              </button>
              <button
                type="button"
                className={`filter-chip${sourceMode === "inline" ? " active" : ""}`}
                onClick={() => setSourceMode("inline")}
              >
                Inline Starter File
              </button>
              <span className="type-micro mono muted">
                parent: {parentVersionId ? parentVersionId.slice(0, 8) : "root"}
              </span>
            </div>

            <div className="row-inline">
              <input
                type="text"
                className="input-control"
                aria-label="Version label"
                placeholder="Label (e.g. v1-baseline)"
                value={label}
                onChange={(e) => setLabel(e.target.value)}
              />
              <select
                aria-label="Artifact kind"
                className="select-control mono"
                value={kind}
                onChange={(e) =>
                  setKind(e.target.value as "file" | "skill" | "plugin")
                }
              >
                <option value="skill">skill</option>
                <option value="file">file</option>
                <option value="plugin">plugin</option>
              </select>
            </div>

            {sourceMode === "disk" ? (
              <label className="stack-sm">
                <span className="type-micro muted">
                  Local file or skill folder path (private/ and .git/ automatically excluded)
                </span>
                <input
                  type="text"
                  className="input-control mono"
                  placeholder="/path/to/my-skill or /path/to/SKILL.md"
                  value={localPath}
                  onChange={(e) => setLocalPath(e.target.value)}
                />
              </label>
            ) : (
              <>
                <input
                  type="text"
                  className="input-control mono"
                  aria-label="Relative file path"
                  value={inlinePath}
                  onChange={(e) => setInlinePath(e.target.value)}
                />
                <textarea
                  className="textarea-control"
                  aria-label="Initial file content"
                  value={inlineContent}
                  onChange={(e) => setInlineContent(e.target.value)}
                />
              </>
            )}

            {error && <div className="banner-notice fail">{error}</div>}

            {lastExcludedPaths.length > 0 && (
              <div className="banner-notice warn">
                Excluded sensitive/ignored paths:{" "}
                <span className="mono">{lastExcludedPaths.join(", ")}</span>
              </div>
            )}

            {lastDiagnostics.length > 0 && (
              <div className="stack-sm">
                <span className="type-micro muted">
                  F-37 Preflight Diagnostics ({lastDiagnostics.length})
                </span>
                {lastDiagnostics.map((d, i) => (
                  <div key={i} className="hairline-row type-micro">
                    <span className="mono">
                      [{d.severity}] {d.code} ({d.file}:{d.line})
                    </span>
                    <p className="prose">{d.message}</p>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="modal-footer">
            <button
              type="button"
              className="btn"
              disabled={busy}
              onClick={onClose}
            >
              <span>Cancel</span>
            </button>
            <button
              type="submit"
              className="btn btn-primary"
              disabled={
                busy ||
                (sourceMode === "disk"
                  ? localPath.trim().length === 0
                  : inlinePath.trim().length === 0)
              }
            >
              <span>{busy ? "Importing..." : "Import Immutable Version"}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
