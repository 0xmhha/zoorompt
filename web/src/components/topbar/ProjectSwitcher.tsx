import React, { useMemo } from "react";
import type { DataClass, ProjectDTO } from "../../api/schemas";
import { StatusBadge, type StatusBadgeTone } from "../atoms";
import { BrandLockup } from "../BrandMark";

export interface ProjectSwitcherProps {
  projects: ProjectDTO[];
  activeProject: ProjectDTO | null;
  offlineMode: boolean;
  onSelectProject: (projectId: string) => void;
  onOpenCreateProject: () => void;
}

export function dataClassToBadgeTone(dc: DataClass): StatusBadgeTone {
  switch (dc) {
    case "shareable":
      return "pass";
    case "redacted":
      return "warn";
    default:
      return "fail";
  }
}

export function privacyClassTooltip(dc: DataClass): string {
  switch (dc) {
    case "shareable":
      return "프로젝트 데이터 보안 등급 [shareable]: 익명화 완료 상태입니다. 외부 LLM 실험, 팀 공유, 스킬/플러그인 패키징 및 배포가 모두 허용됩니다.";
    case "redacted":
      return "프로젝트 데이터 보안 등급 [redacted]: 민감 정보 자동 마스킹(redaction)을 거친 경우에만 외부 모델 실행과 백업이 허용됩니다.";
    default:
      return "프로젝트 데이터 보안 등급 [local-only]: 외부 네트워크 전송이 완전 차단됩니다. 로컬 편집·비교·Loopback Ollama(127.0.0.1)만 허용됩니다.";
  }
}

export const ProjectSwitcher: React.FC<ProjectSwitcherProps> = ({
  projects,
  activeProject,
  offlineMode,
  onSelectProject,
  onOpenCreateProject,
}) => {
  const dc: DataClass = activeProject?.dataClass ?? "local-only";

  const userProjects = useMemo(
    () => projects.filter((p) => !p.name.startsWith("tutorial:")),
    [projects],
  );
  const tutorialProjects = useMemo(
    () => projects.filter((p) => p.name.startsWith("tutorial:")),
    [projects],
  );

  return (
    <div className="topbar-left">
      <BrandLockup size={20} />
      <span className="topbar-sep">/</span>
      <select
        aria-label="Active project"
        className="select-ghost topbar-project-select"
        value={activeProject?.id ?? ""}
        onChange={(e) => {
          if (e.target.value) onSelectProject(e.target.value);
        }}
      >
        {(!activeProject || projects.length === 0) && (
          <option value="">
            {userProjects.length === 0 ? "No projects yet" : "Select project"}
          </option>
        )}
        {userProjects.map((proj) => (
          <option key={proj.id} value={proj.id}>
            {proj.name}
          </option>
        ))}
        {tutorialProjects.length > 0 && (
          <optgroup label="Tutorial Sandboxes">
            {tutorialProjects.map((proj) => (
              <option key={proj.id} value={proj.id}>
                {proj.name}
              </option>
            ))}
          </optgroup>
        )}
      </select>

      <button
        type="button"
        className="btn btn-sm"
        onClick={onOpenCreateProject}
        title="Create a new prompt or skill project"
      >
        <span>+ New</span>
      </button>

      {activeProject && (
        <StatusBadge
          tone={dataClassToBadgeTone(dc)}
          dot
          mono
          title={privacyClassTooltip(dc)}
          className="topbar-privacy-badge"
          testId="topbar-privacy-badge"
        >
          {dc}
        </StatusBadge>
      )}

      {offlineMode && (
        <StatusBadge
          tone="warn"
          dot
          testId="offline-keyless-chip"
          className="topbar-offline-badge"
          title="Zero external API keys configured or offline mode active; local editing, diff, timeline, search, and Loopback Ollama remain available (INF-14)."
        >
          Local / Keyless
        </StatusBadge>
      )}
    </div>
  );
};
