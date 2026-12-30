import React from "react";

export type StatusBadgeTone =
  | "neutral"
  | "info"
  | "pass"
  | "warn"
  | "fail"
  | "accent";

export interface StatusBadgeProps {
  children: React.ReactNode;
  tone?: StatusBadgeTone;
  mono?: boolean;
  dot?: boolean;
  title?: string;
  className?: string;
  testId?: string;
}

export const StatusBadge: React.FC<StatusBadgeProps> = ({
  children,
  tone = "neutral",
  mono = false,
  dot = false,
  title,
  className,
  testId,
}) => {
  const classes = [
    "atom-status-badge",
    `tone-${tone}`,
    mono ? "mono" : "",
    className ?? "",
  ]
    .filter(Boolean)
    .join(" ");

  return (
    <span
      className={classes}
      title={title}
      data-testid={testId}
      data-tone={tone}
    >
      {dot && <span className="atom-status-dot" aria-hidden="true" />}
      {children}
    </span>
  );
};
