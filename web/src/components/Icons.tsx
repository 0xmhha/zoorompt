import React from "react";

interface IconProps {
  size?: number;
}

const baseProps = (size: number) => ({
  width: size,
  height: size,
  viewBox: "0 0 18 18",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.5,
  strokeLinecap: "round" as const,
  strokeLinejoin: "round" as const,
  "aria-hidden": true,
});

export const IconEditor: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M10.5 2.5H4.5A1.5 1.5 0 0 0 3 4v10a1.5 1.5 0 0 0 1.5 1.5h9A1.5 1.5 0 0 0 15 14V7" />
    <path d="M12.75 2.75a1.5 1.5 0 0 1 2.12 2.12L9 10.75l-2.5.62.62-2.5 5.63-6.12Z" />
  </svg>
);

export const IconPlayground: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <rect x="2.25" y="3" width="13.5" height="12" rx="2" />
    <path d="M5.5 7l2.5 2-2.5 2" />
    <path d="M9.75 11h2.75" />
  </svg>
);

export const IconTimeline: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <circle cx="4.5" cy="9" r="1.75" />
    <circle cx="13.5" cy="4.75" r="1.75" />
    <circle cx="13.5" cy="13.25" r="1.75" />
    <path d="M6.25 9h2.25c1.25 0 1.5-4.25 3.25-4.25" />
    <path d="M8.5 9c1.25 0 1.5 4.25 3.25 4.25" />
  </svg>
);

export const IconPlugins: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <rect x="2.5" y="2.5" width="5.25" height="5.25" rx="1.2" />
    <rect x="10.25" y="2.5" width="5.25" height="5.25" rx="1.2" />
    <rect x="2.5" y="10.25" width="5.25" height="5.25" rx="1.2" />
    <rect x="10.25" y="10.25" width="5.25" height="5.25" rx="1.2" />
  </svg>
);

export const IconPublish: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M9 11.5V3" />
    <path d="M5.75 6.25L9 3l3.25 3.25" />
    <path d="M3 11.5v2A1.5 1.5 0 0 0 4.5 15h9a1.5 1.5 0 0 0 1.5-1.5v-2" />
  </svg>
);

export const IconTutorials: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M2.5 4.25A1.75 1.75 0 0 1 4.25 2.5H9v12H4.25A1.75 1.75 0 0 0 2.5 16.25v-12Z" />
    <path d="M15.5 4.25A1.75 1.75 0 0 0 13.75 2.5H9v12h4.75a1.75 1.75 0 0 1 1.75 1.75v-12Z" />
  </svg>
);

export const IconSettings: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <circle cx="9" cy="9" r="2.25" />
    <path d="M9 2.5v1.6M9 13.9v1.6M3.5 9h1.6M12.9 9h1.6M4.8 4.8l1.15 1.15M12.05 12.05l1.15 1.15M13.2 4.8l-1.15 1.15M5.95 12.05L4.8 13.2" />
  </svg>
);

export const IconSidebarToggle: React.FC<IconProps> = ({ size = 16 }) => (
  <svg {...baseProps(size)}>
    <rect x="2.25" y="3" width="13.5" height="12" rx="1.75" />
    <path d="M6.75 3v12" />
  </svg>
);

export const IconLock: React.FC<IconProps> = ({ size = 12 }) => (
  <svg {...baseProps(size)}>
    <rect x="4" y="8" width="10" height="7" rx="1.5" />
    <path d="M6.25 8V5.75a2.75 2.75 0 0 1 5.5 0V8" />
  </svg>
);

export const IconTheme: React.FC<IconProps> = ({ size = 15 }) => (
  <svg {...baseProps(size)}>
    <circle cx="9" cy="9" r="5.5" />
    <path d="M9 3.5v11" />
    <path d="M9 6.5h4.5M9 9h5.25M9 11.5h4.5" />
  </svg>
);

export const IconSearch: React.FC<IconProps> = ({ size = 14 }) => (
  <svg {...baseProps(size)}>
    <circle cx="8" cy="8" r="4.75" />
    <path d="M11.75 11.75L15.25 15.25" />
  </svg>
);

export const IconStop: React.FC<IconProps> = ({ size = 13 }) => (
  <svg {...baseProps(size)}>
    <circle cx="9" cy="9" r="6.25" />
    <rect x="6.5" y="6.5" width="5" height="5" rx="0.75" fill="currentColor" />
  </svg>
);
