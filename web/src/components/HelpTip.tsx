import React, { useEffect, useId, useRef, useState } from "react";
import { IconHelp } from "./Icons";

export interface HelpTipProps {
  /** Short bold heading shown at the top of the popover. */
  title: string;
  /** Plain-language explanation of what the control or concept means. */
  body: string;
  /** Optional explicit explanation of what changes when the user modifies this option. */
  impact?: string;
  /** Optional horizontal alignment of the floating popover relative to the '?' button. */
  align?: "left" | "right" | "center";
}

/**
 * Accessible inline `?` help popover explaining zoorompt options & concepts in plain language.
 * Opens on click, closes on Escape or outside click; zero inline styles (strict CSP safe).
 */
export const HelpTip: React.FC<HelpTipProps> = ({
  title,
  body,
  impact,
  align = "center",
}) => {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLSpanElement | null>(null);
  const tipId = useId();

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    const onPointerDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("mousedown", onPointerDown);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("mousedown", onPointerDown);
    };
  }, [open]);

  return (
    <span className="help-tip-wrap" ref={rootRef}>
      <button
        type="button"
        className={`help-tip-trigger${open ? " active" : ""}`}
        aria-label={`도움말: ${title}`}
        aria-expanded={open}
        aria-controls={open ? tipId : undefined}
        title={title}
        onClick={(e) => {
          e.stopPropagation();
          setOpen((v) => !v);
        }}
      >
        <IconHelp size={12} />
      </button>
      {open && (
        <div
          id={tipId}
          role="dialog"
          aria-label={title}
          className={`help-tip-popover align-${align}`}
          onClick={(e) => e.stopPropagation()}
        >
          <div className="help-tip-title">{title}</div>
          <p className="help-tip-body">{body}</p>
          {impact && (
            <div className="help-tip-impact">
              <span className="help-tip-impact-label">영향:</span> {impact}
            </div>
          )}
        </div>
      )}
    </span>
  );
};
