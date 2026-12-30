import React from "react";

export interface SidebarItemCardProps {
  title: string;
  subtitle?: string;
  leading?: React.ReactNode;
  trailing?: React.ReactNode;
  active?: boolean;
  accentBar?: boolean;
  bordered?: boolean;
  titleAttr?: string;
  onClick: () => void;
  className?: string;
  testId?: string;
}

export const SidebarItemCard: React.FC<SidebarItemCardProps> = ({
  title,
  subtitle,
  leading,
  trailing,
  active = false,
  accentBar = false,
  bordered = false,
  titleAttr,
  onClick,
  className,
  testId,
}) => {
  const hasSubtitle = Boolean(subtitle);
  const classes = [
    "sidebar-item-card",
    active ? "active" : "",
    accentBar ? "has-accent-bar" : "",
    bordered ? "is-bordered" : "",
    hasSubtitle ? "is-multiline" : "",
    className ?? "",
  ]
    .filter(Boolean)
    .join(" ");

  const hasLeading =
    leading !== undefined && leading !== null && leading !== false;
  const hasTrailing =
    trailing !== undefined && trailing !== null && trailing !== false;

  return (
    <button
      type="button"
      className={classes}
      title={titleAttr ?? title}
      aria-current={active ? "true" : undefined}
      data-testid={testId}
      onClick={onClick}
    >
      {hasLeading && (
        <span className="sidebar-item-leading" aria-hidden="true">
          {leading}
        </span>
      )}
      <span className="sidebar-item-main">
        <span className="sidebar-item-title">{title}</span>
        {hasSubtitle && (
          <span className="sidebar-item-subtitle mono">{subtitle}</span>
        )}
      </span>
      {hasTrailing && (
        <span className="sidebar-item-trailing">{trailing}</span>
      )}
    </button>
  );
};
