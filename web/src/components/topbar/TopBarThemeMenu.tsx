import React, { useEffect, useMemo, useRef, useState } from "react";
import type { ThemePackDTO } from "../../api/schemas";
import type { ThemeMode } from "../../state/workspaceReducer";
import { IconTheme, ThemeSwatches } from "../Icons";

export interface TopBarThemeMenuProps {
  theme: ThemeMode;
  themes?: ThemePackDTO[];
  activeThemeId?: string;
  onCycleTheme: () => void;
  onSelectTheme?: (themeId: string) => void;
  onOpenThemeGallery?: () => void;
  /** Optional initial open flag for clean SSR unit testing. */
  defaultOpen?: boolean;
}

const DEFAULT_PREVIEW_SWATCHES = ["#F7F6F3", "#FFFFFF", "#141416"];

export const TopBarThemeMenu: React.FC<TopBarThemeMenuProps> = ({
  theme,
  themes = [],
  activeThemeId = "builtin:archival-stone",
  onCycleTheme,
  onSelectTheme,
  onOpenThemeGallery,
  defaultOpen = false,
}) => {
  const [open, setOpen] = useState(defaultOpen);
  const themePickerRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
      }
    };
    const handleMouseDown = (e: MouseEvent) => {
      if (
        themePickerRef.current &&
        e.target instanceof Node &&
        !themePickerRef.current.contains(e.target)
      ) {
        setOpen(false);
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    window.addEventListener("mousedown", handleMouseDown);
    return () => {
      window.removeEventListener("keydown", handleKeyDown);
      window.removeEventListener("mousedown", handleMouseDown);
    };
  }, [open]);

  const builtinThemes = useMemo(
    () => themes.filter((t) => t.source === "builtin"),
    [themes],
  );
  const pluginThemes = useMemo(
    () => themes.filter((t) => t.source === "plugin"),
    [themes],
  );
  const activeTheme = useMemo(
    () => themes.find((t) => t.id === activeThemeId) ?? themes[0] ?? null,
    [themes, activeThemeId],
  );
  const activePreviewSwatches =
    activeTheme && activeTheme.previewSwatches.length > 0
      ? activeTheme.previewSwatches.slice(0, 3)
      : DEFAULT_PREVIEW_SWATCHES;

  return (
    <div className="theme-picker-wrap" ref={themePickerRef}>
      <button
        type="button"
        className={`icon-btn topbar-theme-btn${open ? " active" : ""}`}
        aria-label={`테마 선택 및 화면 모드 (${theme})`}
        aria-expanded={open}
        aria-haspopup="menu"
        data-testid="topbar-theme-picker-btn"
        title={
          activeTheme
            ? `화면 모드: ${theme} · 테마: ${activeTheme.name}`
            : `화면 모드: ${theme} · 테마 선택 (Theme Picker)`
        }
        onClick={() => setOpen((prev) => !prev)}
      >
        <IconTheme size={14} />
        <ThemeSwatches
          swatches={activePreviewSwatches}
          size={10}
          label={
            activeTheme
              ? `${activeTheme.name} 색상 팔레트`
              : "현재 테마 색상 팔레트"
          }
        />
        <span className="mono type-micro">{theme}</span>
      </button>

      {open && (
        <div
          className="theme-popover"
          role="menu"
          aria-label="워크벤치 테마 선택"
          data-testid="topbar-theme-popover"
        >
          <div className="theme-popover-section">
            <div className="theme-popover-section-title">화면 모드</div>
            <div className="theme-popover-mode-row">
              <button
                type="button"
                className="active"
                data-testid="topbar-theme-mode-cycle"
                onClick={onCycleTheme}
                title={`Theme: ${theme} (click to cycle auto → light → dark)`}
              >
                <IconTheme size={13} />
                <span className="mono">{theme}</span>
                <span className="type-micro muted">auto → light → dark</span>
              </button>
            </div>
          </div>

          <div className="theme-popover-section">
            <div className="theme-popover-section-title">
              기본 테마 (Built-in Themes)
            </div>
            {builtinThemes.length > 0 ? (
              builtinThemes.map((t) => {
                const isSelected = t.id === activeThemeId;
                return (
                  <button
                    key={t.id}
                    type="button"
                    role="menuitemradio"
                    aria-checked={isSelected}
                    className={`theme-popover-item${isSelected ? " active" : ""}`}
                    onClick={() => {
                      onSelectTheme?.(t.id);
                      setOpen(false);
                    }}
                  >
                    <span className="theme-popover-item-name">
                      <span>{t.name}</span>
                      {isSelected && (
                        <span
                          className="theme-popover-check"
                          aria-label="활성 테마"
                        >
                          ✓
                        </span>
                      )}
                    </span>
                    <ThemeSwatches
                      swatches={t.previewSwatches}
                      size={11}
                      label={`${t.name} 색상 스와치`}
                    />
                  </button>
                );
              })
            ) : (
              <p className="theme-popover-hint type-micro muted">
                기본 테마 목록을 불러오는 중입니다.
              </p>
            )}
          </div>

          <div className="theme-popover-section">
            <div className="theme-popover-section-title">
              설치된 테마 플러그인 (Installed Theme Plugins)
            </div>
            {pluginThemes.length > 0 ? (
              pluginThemes.map((t) => {
                const isSelected = t.id === activeThemeId;
                return (
                  <button
                    key={t.id}
                    type="button"
                    role="menuitemradio"
                    aria-checked={isSelected}
                    className={`theme-popover-item${isSelected ? " active" : ""}`}
                    onClick={() => {
                      onSelectTheme?.(t.id);
                      setOpen(false);
                    }}
                  >
                    <span className="theme-popover-item-name">
                      <span>{t.name}</span>
                      {isSelected && (
                        <span
                          className="theme-popover-check"
                          aria-label="활성 테마"
                        >
                          ✓
                        </span>
                      )}
                    </span>
                    <ThemeSwatches
                      swatches={t.previewSwatches}
                      size={11}
                      label={`${t.name} 색상 스와치`}
                    />
                  </button>
                );
              })
            ) : (
              <p className="theme-popover-hint type-micro muted">
                플러그인 카탈로그에서 테마 추가 가능
              </p>
            )}
          </div>

          <div className="theme-popover-footer">
            <button
              type="button"
              className="theme-popover-gallery-btn"
              onClick={() => {
                setOpen(false);
                onOpenThemeGallery?.();
              }}
            >
              <span>외관 &amp; 테마 설정 열기 →</span>
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
