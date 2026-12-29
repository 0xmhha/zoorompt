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

export const IconPlaybook: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M4.5 2.75h9A1.5 1.5 0 0 1 15 4.25v10.5a.75.75 0 0 1-1.15.63L9 12.25l-4.85 3.13A.75.75 0 0 1 3 14.75V4.25a1.5 1.5 0 0 1 1.5-1.5Z" />
    <path d="M6.5 6.5h5M6.5 9.25h3.5" />
  </svg>
);

export const IconAgent: React.FC<IconProps> = ({ size = 15 }) => (
  <svg {...baseProps(size)}>
    <rect x="3" y="5" width="12" height="9" rx="2.25" />
    <path d="M9 2.5V5M6.75 9.5h.01M11.25 9.5h.01" />
    <circle cx="6.75" cy="9.5" r="0.6" fill="currentColor" />
    <circle cx="11.25" cy="9.5" r="0.6" fill="currentColor" />
    <path d="M6.75 11.75h4.5" />
  </svg>
);

export const IconSparkles: React.FC<IconProps> = ({ size = 15 }) => (
  <svg {...baseProps(size)}>
    <path d="M9 2.5l1.35 3.65L14 7.5l-3.65 1.35L9 12.5l-1.35-3.65L4 7.5l3.65-1.35L9 2.5Z" />
    <path d="M14 12.25l.65 1.6 1.6.65-1.6.65-.65 1.6-.65-1.6-1.6-.65 1.6-.65.65-1.6Z" />
  </svg>
);

export const IconHelp: React.FC<IconProps> = ({ size = 13 }) => (
  <svg {...baseProps(size)}>
    <circle cx="9" cy="9" r="6.75" />
    <path d="M7.15 7.1a1.9 1.9 0 0 1 3.7.65c0 1.25-1.85 1.55-1.85 2.75" />
    <circle cx="9" cy="12.9" r="0.55" fill="currentColor" />
  </svg>
);

export const IconPluginLint: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M3.5 9.25 7 12.75 14.5 5.25" />
    <circle cx="9" cy="9" r="6.75" />
  </svg>
);

export const IconPluginFormat: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M3.5 5h11M3.5 9h8M3.5 13h11M13 7.5l2 1.5-2 1.5" />
  </svg>
);

export const IconPluginReview: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M3.25 4.25h11.5v8.25H7.25L4 15v-2.5h-.75V4.25Z" />
    <path d="M6.25 7.5h5.5M6.25 10h3.5" />
  </svg>
);

export const IconPluginSnippet: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M6.5 5.5 3 9l3.5 3.5M11.5 5.5 15 9l-3.5 3.5M10 4l-2 10" />
  </svg>
);

export const IconPluginBook: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M3.5 3.25h4.25A1.75 1.75 0 0 1 9.5 5v9.75H5a1.5 1.5 0 0 0-1.5 1.5v-13Z" />
    <path d="M14.5 3.25h-3.25A1.75 1.75 0 0 0 9.5 5v9.75H13a1.5 1.5 0 0 1 1.5 1.5v-13Z" />
  </svg>
);

export const IconPluginGrade: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M3.25 13.75h11.5" />
    <rect x="4.25" y="8.75" width="2.25" height="5" rx="0.5" />
    <rect x="7.875" y="5.75" width="2.25" height="8" rx="0.5" />
    <rect x="11.5" y="3.5" width="2.25" height="10.25" rx="0.5" />
  </svg>
);

export const IconPluginLens: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <circle cx="8.25" cy="8.25" r="4.75" />
    <path d="M11.75 11.75 15 15" />
    <path d="M6.25 8.25h4M8.25 6.25v4" />
  </svg>
);

export const IconPluginShield: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M9 2.5 14.5 4.75v4.1c0 3.25-2.25 5.7-5.5 6.65-3.25-.95-5.5-3.4-5.5-6.65v-4.1L9 2.5Z" />
    <path d="M6.75 9l1.6 1.6L11.5 7.5" />
  </svg>
);

export const IconPluginStorage: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <ellipse cx="9" cy="4.75" rx="5.5" ry="2" />
    <path d="M3.5 4.75v8.5c0 1.1 2.46 2 5.5 2s5.5-.9 5.5-2v-8.5" />
    <path d="M3.5 9c0 1.1 2.46 2 5.5 2s5.5-.9 5.5-2" />
  </svg>
);

export const IconPluginPuzzle: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M6.5 3.5h5v2.2a1.4 1.4 0 1 1 0 2.6v2.2h-2.2a1.4 1.4 0 1 1-2.6 0H4.5v-5h2a1.4 1.4 0 1 1 0-2Z" />
  </svg>
);

export const IconPalette: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M9 2.5a6.5 6.5 0 1 0 0 13h1.35a1.65 1.65 0 0 0 1.2-2.78 1.5 1.5 0 0 1 1.1-2.52H14a1.5 1.5 0 0 0 1.5-1.5A6.2 6.2 0 0 0 9 2.5Z" />
    <circle cx="6.2" cy="7.3" r="0.8" fill="currentColor" stroke="none" />
    <circle cx="9" cy="5.7" r="0.8" fill="currentColor" stroke="none" />
    <circle cx="11.8" cy="7.3" r="0.8" fill="currentColor" stroke="none" />
    <circle cx="6.5" cy="10.7" r="0.8" fill="currentColor" stroke="none" />
  </svg>
);

export const IconCoffee: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M3.5 7h8.75v4.5a3.5 3.5 0 0 1-3.5 3.5H7a3.5 3.5 0 0 1-3.5-3.5V7Z" />
    <path d="M12.25 8h1.5a1.75 1.75 0 0 1 0 3.5h-1.5" />
    <path d="M6 3.5c0 .9.7 1.1.7 2M8.75 3.25c0 .9.7 1.1.7 2" />
  </svg>
);

export const IconFeedback: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M3.25 4.25h11.5a1.25 1.25 0 0 1 1.25 1.25v6.25a1.25 1.25 0 0 1-1.25 1.25H7.25L4 15.5V13h-.75A1.25 1.25 0 0 1 2 11.75V5.5a1.25 1.25 0 0 1 1.25-1.25Z" />
    <path d="M6 7.75h6M6 10.25h3.75" />
  </svg>
);

export const IconAcademy: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M9 3.25 2.5 6.5 9 9.75l6.5-3.25L9 3.25Z" />
    <path d="M4.75 7.8v3.7c0 1.2 1.9 2.25 4.25 2.25s4.25-1.05 4.25-2.25V7.8" />
    <path d="M15.5 6.5v4.5" />
  </svg>
);

export const IconTrophy: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <path d="M5.5 3.25h7v4a3.5 3.5 0 0 1-7 0v-4Z" />
    <path d="M5.5 4.75H3.5a1.5 1.5 0 0 0 0 3h2M12.5 4.75h2a1.5 1.5 0 0 1 0 3h-2" />
    <path d="M9 10.75v3M6.25 14.75h5.5" />
  </svg>
);

export const IconPlacement: React.FC<IconProps> = ({ size = 17 }) => (
  <svg {...baseProps(size)}>
    <rect x="3" y="3.25" width="7.5" height="2.75" rx="0.8" />
    <rect x="3" y="7.75" width="7.5" height="2.75" rx="0.8" />
    <rect x="3" y="12.25" width="7.5" height="2.75" rx="0.8" />
    <path d="M14 4.5v9M12.25 6.25 14 4.5l1.75 1.75M12.25 11.75 14 13.5l1.75-1.75" />
  </svg>
);

const SAFE_SWATCH_RE =
  /^(#[0-9a-fA-F]{3,8}|(oklch|rgb|rgba|hsl|hsla)\([0-9a-zA-Z.,%\s/+-]+\))$/;

/**
 * 100% CSP-safe color swatch strip rendered using SVG presentation `fill`
 * attributes (zero inline `style=` attributes, N-10 compliant).
 */
export const ThemeSwatches: React.FC<{
  swatches: string[];
  size?: number;
  label?: string;
}> = ({ swatches, size = 12, label = "Theme color palette" }) => {
  const safe = swatches
    .filter((s) => typeof s === "string" && SAFE_SWATCH_RE.test(s.trim()))
    .slice(0, 5);
  if (safe.length === 0) return null;
  const r = size * 0.42;
  const gap = size * 0.28;
  const step = size * 0.84 + gap;
  const width = Math.ceil(safe.length * step + 2);
  const height = size + 2;

  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      className="theme-swatches-svg"
      role="img"
      aria-label={label}
    >
      {safe.map((color, idx) => (
        <circle
          key={`${color}-${idx}`}
          cx={r + 1 + idx * step}
          cy={height / 2}
          r={r}
          fill={color.trim()}
          stroke="currentColor"
          strokeOpacity={0.22}
          strokeWidth={0.9}
        />
      ))}
    </svg>
  );
};

export const PluginIcon: React.FC<{ icon?: string; size?: number }> = ({
  icon,
  size = 17,
}) => {
  switch (icon) {
    case "lint":
      return <IconPluginLint size={size} />;
    case "format":
      return <IconPluginFormat size={size} />;
    case "review":
      return <IconPluginReview size={size} />;
    case "snippet":
      return <IconPluginSnippet size={size} />;
    case "book":
      return <IconPluginBook size={size} />;
    case "grade":
      return <IconPluginGrade size={size} />;
    case "lens":
      return <IconPluginLens size={size} />;
    case "shield":
      return <IconPluginShield size={size} />;
    case "storage":
      return <IconPluginStorage size={size} />;
    case "palette":
      return <IconPalette size={size} />;
    default:
      return <IconPluginPuzzle size={size} />;
  }
};
