import React from "react";

export interface BrandMarkProps {
  size?: number;
  variant?: "auto" | "light" | "dark";
  className?: string;
}

/**
 * Canonical C-2 4-Toe Architectural Prompt Footprint (author-approved 2026-12-22).
 * Exact SVG geometry from docs/design/brand/zoorompt-mark-{light,dark}.svg.
 * Zero external asset URLs (CSP default-src 'self').
 */
export const BrandMark: React.FC<BrandMarkProps> = ({
  size = 22,
  variant = "auto",
  className = "brand-mark-svg",
}) => {
  const bgFill =
    variant === "light"
      ? "#141416"
      : variant === "dark"
        ? "#F2F2F4"
        : "var(--action-primary-bg, #141416)";
  const fgFill =
    variant === "light"
      ? "#FFFFFF"
      : variant === "dark"
        ? "#0B0B0D"
        : "var(--brand-mark-fg, #FFFFFF)";

  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 32 32"
      fill="none"
      className={className}
      role="img"
      aria-label="zoorompt C-2 prompt footprint mark"
      data-brand-mark="c2-paw"
    >
      <rect x="1" y="1" width="30" height="30" rx="7.5" fill={bgFill} />
      <ellipse
        cx="7.8"
        cy="14.6"
        rx="2.15"
        ry="2.75"
        transform="rotate(-18 7.8 14.6)"
        fill={fgFill}
      />
      <ellipse
        cx="13.1"
        cy="9.6"
        rx="2.2"
        ry="2.9"
        transform="rotate(-6 13.1 9.6)"
        fill={fgFill}
      />
      <ellipse
        cx="18.9"
        cy="9.6"
        rx="2.2"
        ry="2.9"
        transform="rotate(6 18.9 9.6)"
        fill={fgFill}
      />
      <ellipse
        cx="24.2"
        cy="14.6"
        rx="2.15"
        ry="2.75"
        transform="rotate(18 24.2 14.6)"
        fill={fgFill}
      />
      <path
        d="M10.2 21.8 C10.2 18.2 12.8 15.8 16 15.8 C19.2 15.8 21.8 18.2 21.8 21.8 C21.8 23.8 20.4 25 18.8 25 C17.5 25 16.8 24.2 16 24.2 C15.2 24.2 14.5 25 13.2 25 C11.6 25 10.2 23.8 10.2 21.8 Z"
        fill={fgFill}
      />
      <path
        d="M14.2 18.3 L17.9 20.5 L14.2 22.7"
        stroke={bgFill}
        strokeWidth="2.1"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
};

export interface VerifiedStampProps {
  size?: number;
  className?: string;
}

/**
 * Canonical C-2 Verified Release Stamp (F-43).
 * Exact SVG geometry from docs/design/brand/zoorompt-stamp-verified.svg.
 */
export const VerifiedStamp: React.FC<VerifiedStampProps> = ({
  size = 44,
  className,
}) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 64 64"
    fill="none"
    className={className}
    role="img"
    aria-label="zoorompt verified release stamp"
    data-brand-stamp="c2-verified"
  >
    <circle
      cx="32"
      cy="32"
      r="29"
      stroke="var(--state-pass, #16794B)"
      strokeWidth="1.8"
      strokeDasharray="3 2.5"
    />
    <circle
      cx="32"
      cy="32"
      r="24"
      stroke="var(--state-pass, #16794B)"
      strokeWidth="1.3"
    />
    <ellipse
      cx="21.5"
      cy="29.5"
      rx="2.6"
      ry="3.3"
      transform="rotate(-18 21.5 29.5)"
      fill="var(--state-pass, #16794B)"
    />
    <ellipse
      cx="28"
      cy="23.2"
      rx="2.7"
      ry="3.5"
      transform="rotate(-6 28 23.2)"
      fill="var(--state-pass, #16794B)"
    />
    <ellipse
      cx="36"
      cy="23.2"
      rx="2.7"
      ry="3.5"
      transform="rotate(6 36 23.2)"
      fill="var(--state-pass, #16794B)"
    />
    <ellipse
      cx="42.5"
      cy="29.5"
      rx="2.6"
      ry="3.3"
      transform="rotate(18 42.5 29.5)"
      fill="var(--state-pass, #16794B)"
    />
    <path
      d="M24.2 38.6 C24.2 33.8 27.6 30.8 32 30.8 C36.4 30.8 39.8 33.8 39.8 38.6 C39.8 41.2 38 42.8 35.8 42.8 C34.1 42.8 33.1 41.8 32 41.8 C30.9 41.8 29.9 42.8 28.2 42.8 C26 42.8 24.2 41.2 24.2 38.6 Z"
      fill="var(--state-pass, #16794B)"
    />
    <path
      d="M29.6 34.1 L34.4 36.9 L29.6 39.7"
      stroke="var(--bg-canvas, #F6F5F2)"
      strokeWidth="2.4"
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  </svg>
);

export const BrandLockup: React.FC<{ size?: number }> = ({ size = 22 }) => (
  <span className="brand-lockup">
    <BrandMark size={size} />
    <span>zoorompt</span>
  </span>
);
