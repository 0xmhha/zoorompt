import React from "react";
import type { VersionFileDTO } from "../../api/schemas";
import { SidebarItemCard, StatusBadge } from "../atoms";

export interface ExplorerFilesSectionProps {
  files: VersionFileDTO[];
  activeFilePath: string;
  onSelectFile: (path: string) => void;
}

const ExplorerFileIcon: React.FC = () => (
  <svg
    width={14}
    height={14}
    viewBox="0 0 16 16"
    fill="none"
    stroke="currentColor"
    strokeWidth={1.35}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <path d="M9.5 2H4.5A1.5 1.5 0 0 0 3 3.5v9A1.5 1.5 0 0 0 4.5 14h7a1.5 1.5 0 0 0 1.5-1.5V5.5L9.5 2Z" />
    <path d="M9.5 2v3.5H13" />
  </svg>
);

export const ExplorerFilesSection: React.FC<ExplorerFilesSectionProps> = ({
  files,
  activeFilePath,
  onSelectFile,
}) => {
  return (
    <section className="explorer-section" data-testid="explorer-section-files">
      <div className="explorer-section-head">
        <span>Files</span>
        <StatusBadge mono>{files.length}</StatusBadge>
      </div>
      {files.length === 0 ? (
        <p className="type-micro muted">No files in active version.</p>
      ) : (
        <div className="flat-list explorer-card-list">
          {files.map((f) => (
            <SidebarItemCard
              key={f.path}
              leading={<ExplorerFileIcon />}
              title={f.path}
              trailing={
                <span className="type-micro mono muted">{f.sizeBytes}B</span>
              }
              active={activeFilePath === f.path}
              bordered
              onClick={() => onSelectFile(f.path)}
            />
          ))}
        </div>
      )}
    </section>
  );
};
