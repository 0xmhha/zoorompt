import type { Extension } from "@codemirror/state";
import { EditorView } from "@codemirror/view";

/**
 * Reads the per-request CSP style nonce injected by internal/api into
 * `<meta name="csp-nonce" content="<base64>">` (N-03, Wave B1 §3.1).
 * SSR / Node test safe when `document` is undefined.
 */
export function getCSPNonce(doc?: Document | null): string | undefined {
  const targetDoc =
    doc !== undefined
      ? doc
      : typeof document !== "undefined"
        ? document
        : null;
  if (!targetDoc) {
    return undefined;
  }
  const meta = targetDoc.querySelector<HTMLMetaElement>(
    'meta[name="csp-nonce"]',
  );
  const value = meta?.content?.trim();
  return value && value.length > 0 ? value : undefined;
}

/**
 * Returns CodeMirror 6 `EditorView.cspNonce.of(nonce)` when `<meta name="csp-nonce">`
 * is present so CodeMirror 6 and `@codemirror/merge` style tags satisfy strict
 * `style-src 'self' 'nonce-...'` with zero `'unsafe-inline'` (N-03).
 */
export function getCodeMirrorCSPExtensions(doc?: Document | null): Extension[] {
  const nonce = getCSPNonce(doc);
  return nonce ? [EditorView.cspNonce.of(nonce)] : [];
}
