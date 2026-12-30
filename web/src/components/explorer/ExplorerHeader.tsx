import React from "react";

export interface ExplorerHeaderProps {
  title: string;
  onClose?: () => void;
}

export const ExplorerHeader: React.FC<ExplorerHeaderProps> = ({
  title,
  onClose,
}) => {
  return (
    <div className="explorer-context-head">
      <span
        className="explorer-context-title"
        data-testid="explorer-context-title"
      >
        {title}
      </span>
      <div className="explorer-context-actions">
        <kbd className="explorer-kbd">⌘B</kbd>
        {onClose && (
          <button
            type="button"
            className="explorer-close-btn"
            data-testid="explorer-close-btn"
            aria-label="사이드바 접기"
            title="사이드바 접기 (⌘B)"
            onClick={onClose}
          >
            ×
          </button>
        )}
      </div>
    </div>
  );
};
