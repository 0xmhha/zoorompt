import React, { useState } from "react";
import type { ProjectDTO, ReleaseDTO, VersionDTO } from "../api/schemas";
import { VerifiedStamp } from "../components/BrandMark";

export interface PublishViewProps {
  project: ProjectDTO | null;
  activeVersion: VersionDTO | null;
  releases: ReleaseDTO[];
  onPackageLocal: (target: "claude-plugin" | "codex-skill" | "agy-plugin") => void;
  onPublishGitHub: (mode: "pr" | "tag" | "release", tag: string) => void;
  onInstallLiveClient: (client: "claude-code" | "codex" | "agy") => void;
}

export const PublishView: React.FC<PublishViewProps> = ({
  project,
  activeVersion,
  releases,
  onPackageLocal,
  onPublishGitHub,
  onInstallLiveClient,
}) => {
  const [target, setTarget] = useState<"claude-plugin" | "codex-skill" | "agy-plugin">(
    "claude-plugin",
  );
  const [ghMode, setGhMode] = useState<"pr" | "tag" | "release">("release");
  const [tag, setTag] = useState("v1.1.0");
  const [liveClient, setLiveClient] = useState<"claude-code" | "codex" | "agy">(
    "claude-code",
  );
  const [confirmLiveCmd, setConfirmLiveCmd] = useState(false);

  const effectiveClass =
    activeVersion?.effectiveDataClass ?? project?.dataClass ?? "local-only";
  const isShareable = effectiveClass === "shareable";

  const undoPreview =
    liveClient === "claude-code"
      ? `claude plugin uninstall ${project?.name ?? "skill"}@${tag}`
      : liveClient === "codex"
        ? `rm -rf ~/.codex/skills/${project?.name ?? "skill"}`
        : `rm -rf ~/.agy/plugins/${project?.name ?? "skill"}`;

  return (
    <div className="main-stage" data-testid="publish-view">
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">
            Publish, Cross-Vendor Package &amp; Live Client Check
          </h2>
          <span className="privacy-chip" data-class={effectiveClass}>
            {effectiveClass}
          </span>
        </div>
        {isShareable && <VerifiedStamp size={34} />}
      </div>

      <div className="stage-scroll stack-md">
        {/* F-42: Cross-Vendor Local Packager */}
        <section className="stack-sm">
          <h3 className="type-heading">
            1. Cross-Vendor Local Packager (F-42)
          </h3>
          <p className="prose">
            Generates deterministic vendor-native bundle artifacts into your
            local output directory by default without any network egress.
          </p>
          <div className="row-inline">
            <select
              aria-label="Vendor bundle target"
              className="select-control mono"
              value={target}
              onChange={(e) =>
                setTarget(
                  e.target.value as "claude-plugin" | "codex-skill" | "agy-plugin",
                )
              }
            >
              <option value="claude-plugin">claude-plugin (.claude-plugin)</option>
              <option value="codex-skill">codex-skill (SKILL.md bundle)</option>
              <option value="agy-plugin">agy-plugin (antigravity manifest)</option>
            </select>
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => onPackageLocal(target)}
            >
              <span>Build Local Bundle</span>
            </button>
          </div>
        </section>

        {/* F-43: Shareable-Only GitHub PR / Tag / Release */}
        <section className="hairline-row stack-sm">
          <div className="row-between">
            <h3 className="type-heading">
              2. GitHub PR / Tag / Release (F-43 · shareable only)
            </h3>
            <span className="mono type-micro muted">D-14 egress barrier</span>
          </div>

          {!isShareable ? (
            <div className="banner-notice fail">
              <strong>SHAREABLE_ONLY_REQUIRED (403)</strong>: Effective class is{" "}
              <span className="mono">{effectiveClass}</span>. Only{" "}
              <span className="mono">shareable</span> versions with{" "}
              <span className="mono">shareable</span> cited experiments can be
              published to GitHub. Switch to a <span className="mono">shareable</span>{" "}
              project to publish.
            </div>
          ) : (
            <div className="banner-notice pass">
              Verified <span className="mono">shareable</span> provenance. Ready for
              author-approved GitHub release with C-2 Verified Release Stamp.
            </div>
          )}

          <div className="row-inline">
            <select
              aria-label="GitHub publish mode"
              className="select-control mono"
              value={ghMode}
              onChange={(e) =>
                setGhMode(e.target.value as "pr" | "tag" | "release")
              }
            >
              <option value="pr">Pull Request</option>
              <option value="tag">Signed Git Tag</option>
              <option value="release">GitHub Release</option>
            </select>
            <input
              type="text"
              className="input-control mono"
              aria-label="Release tag"
              value={tag}
              onChange={(e) => setTag(e.target.value)}
            />
            <button
              type="button"
              className="btn btn-primary"
              disabled={!isShareable}
              onClick={() => onPublishGitHub(ghMode, tag)}
            >
              <span>Publish to GitHub</span>
            </button>
          </div>
        </section>

        {/* F-44: Live Client Read-Only Check & Opt-In Install */}
        <section className="hairline-row stack-sm">
          <h3 className="type-heading">
            3. Live Client Read-Only Check &amp; Opt-In Install (F-44)
          </h3>
          <p className="prose">
            Inspects installed live agent clients read-only without touching
            isolated experiment slots. Opt-in installation records prior state
            and exact undo command.
          </p>

          <div className="row-inline">
            <select
              aria-label="Target live client"
              className="select-control mono"
              value={liveClient}
              onChange={(e) =>
                setLiveClient(e.target.value as "claude-code" | "codex" | "agy")
              }
            >
              <option value="claude-code">Claude Code CLI</option>
              <option value="codex">Codex CLI</option>
              <option value="agy">Antigravity Client</option>
            </select>
            <span className="type-micro mono muted">
              read-only status: installed v1.0.0 · smoke test ready
            </span>
          </div>

          <pre className="code-block">
            {`# Undo Command Preview (recorded in release.undo_command)\n${undoPreview}`}
          </pre>

          <div className="row-inline">
            <label className="row-inline type-micro">
              <input
                type="checkbox"
                checked={confirmLiveCmd}
                onChange={(e) => setConfirmLiveCmd(e.target.checked)}
              />
              <span>
                Confirm opt-in install &amp; smoke test on live client ({liveClient})
              </span>
            </label>
            <button
              type="button"
              className="btn"
              disabled={!confirmLiveCmd}
              onClick={() => onInstallLiveClient(liveClient)}
            >
              <span>Install &amp; Smoke Test</span>
            </button>
          </div>
        </section>

        {/* Release Ledger */}
        <section className="stack-sm">
          <h3 className="type-heading">Release &amp; Smoke Test History</h3>
          <table className="hairline-table">
            <thead>
              <tr>
                <th>Tag</th>
                <th>Target</th>
                <th>Class</th>
                <th>Smoke Test</th>
                <th>Undo Command</th>
              </tr>
            </thead>
            <tbody>
              {releases.map((rel) => (
                <tr key={rel.id}>
                  <td className="mono">{rel.tag}</td>
                  <td className="mono type-micro">{rel.target}</td>
                  <td className="mono type-micro">{rel.dataClass}</td>
                  <td className="mono type-micro">
                    <span className="row-inline">
                      <span
                        className={`dot ${rel.smokePassed ? "dot-pass" : "dot-fail"}`}
                      />
                      <span>{rel.smokePassed ? "passed" : "failed"}</span>
                    </span>
                  </td>
                  <td className="mono type-micro muted">
                    {rel.undoCommand ?? "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      </div>
    </div>
  );
};
