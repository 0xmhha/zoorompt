import React, { useState } from "react";
import type {
  DeploymentSmokeTestDTO,
  ExperimentSummaryDTO,
  LiveClientPlanDTO,
  LiveClientStatusDTO,
  PackageReportDTO,
  ProjectDTO,
  ReleaseDTO,
  ReleaseRecordDTO,
  VersionDTO,
} from "../api/schemas";
import { VerifiedStamp } from "../components/BrandMark";

export interface PublishViewProps {
  project: ProjectDTO | null;
  activeVersion: VersionDTO | null;
  experiments: ExperimentSummaryDTO[];
  releases: ReleaseDTO[];
  onPackageLocal: (input: {
    targetFormat: "claude-plugin" | "codex-skill" | "agy-plugin";
    outDir?: string;
    semVer?: string;
    recordRelease: boolean;
  }) => Promise<{ report: PackageReportDTO; release?: ReleaseRecordDTO } | null>;
  onPublishGitHub: (input: {
    ownerRepo: string;
    mode: "pr" | "tag" | "release";
    branch?: string;
    baseBranch?: string;
    commitSha?: string;
    tagName?: string;
    title?: string;
    citations?: { experimentIds?: string[] };
  }) => Promise<ReleaseRecordDTO | null>;
  onCheckLiveClient: (
    client: "claude" | "codex" | "agy",
    targetDir: string,
  ) => Promise<LiveClientStatusDTO | null>;
  onPlanLiveClient: (input: {
    client: "claude" | "codex" | "agy";
    packageDir: string;
    targetDir: string;
    backupDir?: string;
  }) => Promise<LiveClientPlanDTO | null>;
  onInstallLiveClient: (input: {
    releaseId: string;
    client: "claude" | "codex" | "agy";
    packageDir: string;
    targetDir: string;
    backupDir?: string;
    confirmCommand: true;
  }) => Promise<DeploymentSmokeTestDTO | null>;
}

export const PublishView: React.FC<PublishViewProps> = ({
  project,
  activeVersion,
  experiments,
  releases,
  onPackageLocal,
  onPublishGitHub,
  onCheckLiveClient,
  onPlanLiveClient,
  onInstallLiveClient,
}) => {
  // F-42 Packager state
  const [target, setTarget] = useState<
    "claude-plugin" | "codex-skill" | "agy-plugin"
  >("claude-plugin");
  const [pkgOutDir, setPkgOutDir] = useState("");
  const [pkgSemVer, setPkgSemVer] = useState("1.0.0");
  const [pkgBusy, setPkgBusy] = useState(false);
  const [lastPackageReport, setLastPackageReport] =
    useState<PackageReportDTO | null>(null);
  const [lastReleaseId, setLastReleaseId] = useState("");

  // F-43 GitHub publish state
  const [ownerRepo, setOwnerRepo] = useState("");
  const [ghMode, setGhMode] = useState<"pr" | "tag" | "release">("pr");
  const [ghBranch, setGhBranch] = useState("release/v1.0.0");
  const [ghBaseBranch, setGhBaseBranch] = useState("main");
  const [ghCommitSha, setGhCommitSha] = useState("");
  const [ghTagName, setGhTagName] = useState("v1.0.0");
  const [ghTitle, setGhTitle] = useState("");
  const [citedExpIds, setCitedExpIds] = useState<string[]>([]);
  const [ghBusy, setGhBusy] = useState(false);

  // F-44 Live client state (100% live-queried, ZERO hardcoded status!)
  const [liveClient, setLiveClient] = useState<"claude" | "codex" | "agy">(
    "claude",
  );
  const [liveTargetDir, setLiveTargetDir] = useState("");
  const [livePackageDir, setLivePackageDir] = useState("");
  const [liveBackupDir, setLiveBackupDir] = useState("");
  const [liveReleaseId, setLiveReleaseId] = useState("");
  const [liveStatus, setLiveStatus] = useState<LiveClientStatusDTO | null>(null);
  const [livePlan, setLivePlan] = useState<LiveClientPlanDTO | null>(null);
  const [liveSmokeResult, setLiveSmokeResult] =
    useState<DeploymentSmokeTestDTO | null>(null);
  const [confirmLiveCmd, setConfirmLiveCmd] = useState(false);
  const [liveBusy, setLiveBusy] = useState(false);

  const effectiveClass =
    activeVersion?.effectiveDataClass ?? project?.dataClass ?? "local-only";
  const isShareable = effectiveClass === "shareable";

  const resolvedReleaseId =
    liveReleaseId || lastReleaseId || releases[0]?.id || "";

  const handleBuildPackage = async () => {
    setPkgBusy(true);
    try {
      const res = await onPackageLocal({
        targetFormat: target,
        outDir: pkgOutDir.trim() || undefined,
        semVer: pkgSemVer.trim() || "1.0.0",
        recordRelease: true,
      });
      if (res) {
        setLastPackageReport(res.report);
        if (res.report.outDir) {
          setLivePackageDir(res.report.outDir);
        }
        if (res.release?.id) {
          setLastReleaseId(res.release.id);
          setLiveReleaseId(res.release.id);
        }
      }
    } finally {
      setPkgBusy(false);
    }
  };

  const handlePublishGitHubSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ownerRepo.trim()) return;
    setGhBusy(true);
    try {
      await onPublishGitHub({
        ownerRepo: ownerRepo.trim(),
        mode: ghMode,
        branch: ghBranch.trim() || undefined,
        baseBranch: ghBaseBranch.trim() || undefined,
        commitSha: ghCommitSha.trim() || undefined,
        tagName: ghTagName.trim() || undefined,
        title: ghTitle.trim() || undefined,
        citations:
          citedExpIds.length > 0 ? { experimentIds: citedExpIds } : undefined,
      });
    } finally {
      setGhBusy(false);
    }
  };

  const handleCheckLive = async () => {
    if (!liveTargetDir.trim()) return;
    setLiveBusy(true);
    try {
      const st = await onCheckLiveClient(liveClient, liveTargetDir.trim());
      setLiveStatus(st);
    } finally {
      setLiveBusy(false);
    }
  };

  const handlePlanLive = async () => {
    if (!livePackageDir.trim() || !liveTargetDir.trim()) return;
    setLiveBusy(true);
    try {
      const plan = await onPlanLiveClient({
        client: liveClient,
        packageDir: livePackageDir.trim(),
        targetDir: liveTargetDir.trim(),
        backupDir: liveBackupDir.trim() || undefined,
      });
      setLivePlan(plan);
      setConfirmLiveCmd(false);
    } finally {
      setLiveBusy(false);
    }
  };

  const handleInstallLive = async () => {
    if (
      !resolvedReleaseId ||
      !livePackageDir.trim() ||
      !liveTargetDir.trim() ||
      !confirmLiveCmd
    ) {
      return;
    }
    setLiveBusy(true);
    try {
      const smoke = await onInstallLiveClient({
        releaseId: resolvedReleaseId,
        client: liveClient,
        packageDir: livePackageDir.trim(),
        targetDir: liveTargetDir.trim(),
        backupDir: liveBackupDir.trim() || undefined,
        confirmCommand: true,
      });
      if (smoke) {
        setLiveSmokeResult(smoke);
        setConfirmLiveCmd(false);
      }
    } finally {
      setLiveBusy(false);
    }
  };

  if (!project || !activeVersion) {
    return (
      <div className="main-stage" data-testid="publish-view">
        <div className="stage-scroll">
          <div className="empty-state-box">
            <h2 className="type-heading">Publish &amp; Live Client Check</h2>
            <p className="prose">
              Create a project and save at least one immutable version before
              packaging cross-vendor bundles or publishing a release.
            </p>
          </div>
        </div>
      </div>
    );
  }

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
            Generates deterministic vendor-native bundle artifacts into a local
            output directory without network egress and records a local release.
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
            <input
              type="text"
              className="input-control mono"
              aria-label="Semantic version"
              placeholder="1.0.0"
              value={pkgSemVer}
              onChange={(e) => setPkgSemVer(e.target.value)}
            />
            <input
              type="text"
              className="input-control mono"
              aria-label="Optional local output directory"
              placeholder="Output dir (optional; defaults to dataDir/exports)"
              value={pkgOutDir}
              onChange={(e) => setPkgOutDir(e.target.value)}
            />
            <button
              type="button"
              className="btn btn-primary"
              disabled={pkgBusy}
              onClick={() => void handleBuildPackage()}
            >
              <span>{pkgBusy ? "Packaging..." : "Build Local Bundle"}</span>
            </button>
          </div>

          {lastPackageReport && (
            <div className="ui-card stack-sm">
              <div className="row-between">
                <strong className="type-heading">
                  Bundle Ready: {lastPackageReport.targetFormat} ({lastPackageReport.semVer})
                </strong>
                <span
                  className={`badge-mono ${
                    lastPackageReport.validation.valid ? "pass" : "fail"
                  }`}
                >
                  {lastPackageReport.validation.valid ? "valid" : "issues found"}
                </span>
              </div>
              <div className="kv-grid">
                <span className="kv-key">outDir</span>
                <span className="kv-val mono">{lastPackageReport.outDir}</span>
                <span className="kv-key">packageDigest</span>
                <span className="kv-val mono">
                  {lastPackageReport.packageDigest.slice(0, 16)}
                </span>
                <span className="kv-key">files</span>
                <span className="kv-val mono">
                  {lastPackageReport.files.map((f) => f.path).join(", ")}
                </span>
              </div>
              {lastPackageReport.validation.issues &&
                lastPackageReport.validation.issues.length > 0 && (
                  <div className="banner-notice warn">
                    {lastPackageReport.validation.issues
                      .map((i) => `[${i.severity}] ${i.code}: ${i.message}`)
                      .join(" · ")}
                  </div>
                )}
            </div>
          )}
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
              published to GitHub.
            </div>
          ) : (
            <div className="banner-notice pass">
              Verified <span className="mono">shareable</span> provenance. Ready
              for author-approved GitHub publish with C-2 Verified Release Stamp.
            </div>
          )}

          <form
            className="stack-sm"
            onSubmit={(e) => void handlePublishGitHubSubmit(e)}
          >
            <div className="row-inline">
              <input
                type="text"
                className="input-control mono"
                aria-label="GitHub repository owner/repo"
                placeholder="owner/repo (e.g. myorg/prompt-skills)"
                value={ownerRepo}
                onChange={(e) => setOwnerRepo(e.target.value)}
              />
              <select
                aria-label="GitHub publish mode"
                className="select-control mono"
                value={ghMode}
                onChange={(e) =>
                  setGhMode(e.target.value as "pr" | "tag" | "release")
                }
              >
                <option value="pr">Pull Request (pr)</option>
                <option value="tag">Signed Git Tag (tag)</option>
                <option value="release">GitHub Release (release)</option>
              </select>
            </div>

            <div className="row-inline">
              {ghMode === "pr" ? (
                <>
                  <input
                    type="text"
                    className="input-control mono"
                    aria-label="PR branch"
                    placeholder="branch (e.g. release/v1.0.0)"
                    value={ghBranch}
                    onChange={(e) => setGhBranch(e.target.value)}
                  />
                  <input
                    type="text"
                    className="input-control mono"
                    aria-label="Base branch"
                    placeholder="baseBranch (default: main)"
                    value={ghBaseBranch}
                    onChange={(e) => setGhBaseBranch(e.target.value)}
                  />
                </>
              ) : (
                <>
                  <input
                    type="text"
                    className="input-control mono"
                    aria-label="Tag name"
                    placeholder="tagName (e.g. v1.0.0)"
                    value={ghTagName}
                    onChange={(e) => setGhTagName(e.target.value)}
                  />
                  <input
                    type="text"
                    className="input-control mono"
                    aria-label="Commit SHA"
                    placeholder="40-hex commitSha"
                    value={ghCommitSha}
                    onChange={(e) => setGhCommitSha(e.target.value)}
                  />
                </>
              )}
              <input
                type="text"
                className="input-control"
                aria-label="PR or Release title"
                placeholder="Title (optional)"
                value={ghTitle}
                onChange={(e) => setGhTitle(e.target.value)}
              />
            </div>

            {experiments.length > 0 && (
              <div className="stack-sm">
                <span className="type-micro muted">
                  Cited Shareable Experiments ({citedExpIds.length} selected)
                </span>
                <div className="row-inline">
                  {experiments.map((ex) => {
                    const checked = citedExpIds.includes(ex.id);
                    return (
                      <label key={ex.id} className="row-inline type-micro mono">
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={(e) =>
                            setCitedExpIds((prev) =>
                              e.target.checked
                                ? [...prev, ex.id]
                                : prev.filter((id) => id !== ex.id),
                            )
                          }
                        />
                        <span>{ex.name}</span>
                      </label>
                    );
                  })}
                </div>
              </div>
            )}

            <div>
              <button
                type="submit"
                className="btn btn-primary"
                disabled={!isShareable || !ownerRepo.trim() || ghBusy}
              >
                <span>{ghBusy ? "Publishing..." : "Publish to GitHub"}</span>
              </button>
            </div>
          </form>
        </section>

        {/* F-44: Live Client Read-Only Check, Plan Preview & Opt-In Install */}
        <section className="hairline-row stack-sm">
          <h3 className="type-heading">
            3. Live Client Read-Only Check, Plan Preview &amp; Opt-In Install (F-44)
          </h3>
          <p className="prose">
            Inspects live agent client directories read-only without touching
            isolated <span className="mono">runs/slot-*</span> slots. Always
            preview the exact install &amp; undo commands before opting in.
          </p>

          <div className="row-inline">
            <select
              aria-label="Target live client"
              className="select-control mono"
              value={liveClient}
              onChange={(e) => {
                setLiveClient(e.target.value as "claude" | "codex" | "agy");
                setLiveStatus(null);
                setLivePlan(null);
              }}
            >
              <option value="claude">Claude Code CLI (claude)</option>
              <option value="codex">Codex CLI (codex)</option>
              <option value="agy">Antigravity Client (agy)</option>
            </select>
            <input
              type="text"
              className="input-control mono"
              aria-label="Live client target directory"
              placeholder="Target dir (e.g. ~/.claude/plugins/my-skill)"
              value={liveTargetDir}
              onChange={(e) => setLiveTargetDir(e.target.value)}
            />
            <button
              type="button"
              className="btn btn-sm"
              disabled={!liveTargetDir.trim() || liveBusy}
              onClick={() => void handleCheckLive()}
            >
              <span>Check Read-Only Status</span>
            </button>
          </div>

          {liveStatus && (
            <div className="ui-card stack-sm" data-testid="live-client-status">
              <div className="row-between">
                <strong className="mono type-micro">
                  {liveStatus.clientName} ({liveStatus.targetFormat})
                </strong>
                <span
                  className={`badge-mono ${liveStatus.installed ? "pass" : "warn"}`}
                >
                  {liveStatus.installed ? "installed" : "not installed"} · readOnly
                </span>
              </div>
              <div className="kv-grid">
                <span className="kv-key">targetDir</span>
                <span className="kv-val mono">{liveStatus.targetDir}</span>
                <span className="kv-key">clientVersion</span>
                <span className="kv-val mono">{liveStatus.clientVersion}</span>
                {liveStatus.installedVersion && (
                  <>
                    <span className="kv-key">installedVer</span>
                    <span className="kv-val mono">
                      {liveStatus.installedVersion}
                    </span>
                  </>
                )}
                <span className="kv-key">files</span>
                <span className="kv-val mono">
                  {liveStatus.files.length > 0
                    ? liveStatus.files.join(", ")
                    : "none"}
                </span>
              </div>
            </div>
          )}

          {/* Step 3b: Plan Preview before Opt-In Install */}
          <div className="row-inline">
            <input
              type="text"
              className="input-control mono"
              aria-label="Packaged bundle directory"
              placeholder="packageDir (from Build Local Bundle)"
              value={livePackageDir}
              onChange={(e) => setLivePackageDir(e.target.value)}
            />
            <input
              type="text"
              className="input-control mono"
              aria-label="Optional backup directory"
              placeholder="backupDir (optional)"
              value={liveBackupDir}
              onChange={(e) => setLiveBackupDir(e.target.value)}
            />
            <input
              type="text"
              className="input-control mono"
              aria-label="Release ID"
              placeholder="releaseId (auto-filled after package)"
              value={resolvedReleaseId}
              onChange={(e) => setLiveReleaseId(e.target.value)}
            />
            <button
              type="button"
              className="btn btn-sm"
              disabled={
                !livePackageDir.trim() || !liveTargetDir.trim() || liveBusy
              }
              onClick={() => void handlePlanLive()}
            >
              <span>Preview Install Plan</span>
            </button>
          </div>

          {livePlan && (
            <div className="ui-card stack-sm" data-testid="live-client-plan">
              <div className="row-between">
                <strong className="type-heading">
                  Install Plan Preview ({livePlan.clientName})
                </strong>
                <span className="mono type-micro muted">
                  priorState: {livePlan.priorState}
                </span>
              </div>
              <pre className="code-block">
                {`# Install Command\n${livePlan.installCommand}\n\n# Undo Command (recorded in deployment_smoke_test)\n${livePlan.undoCommand}`}
              </pre>
              <div className="row-inline">
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={confirmLiveCmd}
                    onChange={(e) => setConfirmLiveCmd(e.target.checked)}
                  />
                  <span>
                    I reviewed the install &amp; undo commands and explicitly opt in
                  </span>
                </label>
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={!confirmLiveCmd || !resolvedReleaseId || liveBusy}
                  onClick={() => void handleInstallLive()}
                >
                  <span>
                    {liveBusy ? "Installing..." : "Install & Smoke Test"}
                  </span>
                </button>
              </div>
            </div>
          )}

          {liveSmokeResult && (
            <div
              className={`banner-notice ${
                liveSmokeResult.status === "passed" ? "pass" : "fail"
              }`}
            >
              Smoke test ({liveSmokeResult.clientName}):{" "}
              <strong>{liveSmokeResult.status}</strong> · undo:{" "}
              <span className="mono">{liveSmokeResult.undoCommand}</span>
            </div>
          )}
        </section>

        {/* Release Ledger */}
        <section className="stack-sm">
          <h3 className="type-heading">
            Release &amp; Smoke Test History ({releases.length})
          </h3>
          {releases.length === 0 ? (
            <p className="prose muted">No releases recorded for this project yet.</p>
          ) : (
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
                          className={`dot ${
                            rel.smokePassed ? "dot-pass" : "dot-warn"
                          }`}
                        />
                        <span>{rel.smokePassed ? "passed" : "pending"}</span>
                      </span>
                    </td>
                    <td className="mono type-micro muted">
                      {rel.undoCommand ?? "—"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      </div>
    </div>
  );
};
