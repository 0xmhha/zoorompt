import React from "react";

export interface SandboxedArtifactFrameProps {
  title: string;
  content: string;
  contentType?: string;
}

/**
 * Opaque HTML/SVG artifact preview (N-10, RT-03).
 * Uses empty sandbox="" (ZERO allow-scripts, ZERO allow-same-origin,
 * ZERO allow-forms, ZERO allow-popups, ZERO allow-top-navigation) and
 * referrerPolicy="no-referrer" so untrusted run outputs can never execute
 * JS or read parent DOM/cookies.
 */
const SANDBOX_META_CSP =
  '<meta http-equiv="Content-Security-Policy" content="default-src \'none\'; style-src \'unsafe-inline\'; img-src data:;">';

export const SandboxedArtifactFrame: React.FC<SandboxedArtifactFrameProps> = ({
  title,
  content,
  contentType = "text/html",
}) => {
  // Defense-in-depth SEC-07: prepend restrictive meta CSP inside srcDoc to block remote image beacons
  // in addition to empty sandbox="" and referrerPolicy="no-referrer".
  const hardenedSrcDoc = SANDBOX_META_CSP + content;
  return (
    <div className="sandbox-frame-wrap" data-testid="sandboxed-artifact-frame">
      <div className="sandbox-frame-head">
        <span>{title}</span>
        <span>sandbox=&quot;&quot; · {contentType} · scripts blocked</span>
      </div>
      <iframe
        className="sandbox-iframe"
        title={`Sandboxed artifact preview: ${title}`}
        sandbox=""
        referrerPolicy="no-referrer"
        srcDoc={hardenedSrcDoc}
      />
    </div>
  );
};
