import React from "react";
import type { UICardDTO } from "../api/schemas";

export type SafeInlineToken =
  | { kind: "text"; value: string }
  | { kind: "strong"; value: string }
  | { kind: "code"; value: string };

const SCRIPT_STYLE_BLOCK_RE =
  /<\s*(script|style|iframe|object|embed|svg|math|form)[^>]*>[\s\S]*?<\s*\/\s*\1\s*>/gi;
const ANY_HTML_TAG_RE = /<\/?[a-z][^>]*>/gi;
const MARKDOWN_IMAGE_RE = /!\[([^\]]*)\]\(([^)]*)\)/g;
const MARKDOWN_LINK_RE = /\[([^\]]+)\]\(([^)]+)\)/g;
const EXTERNAL_URL_RE = /\b(?:https?|ftp|file|data|javascript|vbscript):[^\s)"'<>]+/gi;
const EVENT_HANDLER_RE = /\bon[a-z]+\s*=/gi;

/**
 * Strictly sanitizes hostile plugin text / markdown (F-41, N-10, RT-03):
 * - Strips <script>, <style>, <iframe>, <object>, <embed>, <svg>, and all raw HTML tags.
 * - Strips markdown images (![alt](url)) so plugins cannot beacon external hosts.
 * - Neutralizes external URLs (http/https/javascript/data/vbscript) in markdown links and prose.
 * - Never renders HTML via dangerouslySetInnerHTML.
 */
export function sanitizeCardText(input: string): string {
  let out = input;
  // Remove entire executable/embed HTML blocks including inner content.
  out = out.replace(SCRIPT_STYLE_BLOCK_RE, "");
  // Strip markdown images completely (no remote img tracking beacons).
  out = out.replace(MARKDOWN_IMAGE_RE, (_match, alt: string) =>
    alt.trim() ? `[blocked image: ${alt.trim()}]` : "",
  );
  // Convert markdown links to plain label text (strip href URLs).
  out = out.replace(MARKDOWN_LINK_RE, (_match, label: string) => label);
  // Remove any remaining HTML tags (<img>, <a onclick=...>, etc.).
  out = out.replace(ANY_HTML_TAG_RE, "");
  // Strip any lingering event handler attributes or external/executable schemes.
  out = out.replace(EVENT_HANDLER_RE, "");
  out = out.replace(EXTERNAL_URL_RE, "[blocked-url]");
  return out.replace(/\s{2,}/g, " ").trim();
}

export function sanitizeUICard(card: UICardDTO): UICardDTO {
  return {
    ...card,
    title: sanitizeCardText(card.title),
    body: card.body !== undefined ? sanitizeCardText(card.body) : undefined,
    columns: card.columns?.map((c) => sanitizeCardText(c)),
    rows: card.rows?.map((r) => r.map((cell) => sanitizeCardText(cell))),
    entries: card.entries?.map((e) => ({
      key: sanitizeCardText(e.key),
      value: sanitizeCardText(e.value),
    })),
  };
}

/**
 * Parses sanitized text into safe React inline tokens (**bold**, `code`, text).
 */
export function parseSafeMarkdownInline(input: string): SafeInlineToken[] {
  const safe = sanitizeCardText(input);
  const tokens: SafeInlineToken[] = [];
  const pattern = /(\*\*[^*]+\*\*|`[^`]+`)/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;

  while ((match = pattern.exec(safe)) !== null) {
    if (match.index > lastIndex) {
      tokens.push({ kind: "text", value: safe.slice(lastIndex, match.index) });
    }
    const raw = match[0];
    if (raw.startsWith("**") && raw.endsWith("**")) {
      tokens.push({ kind: "strong", value: raw.slice(2, -2) });
    } else if (raw.startsWith("`") && raw.endsWith("`")) {
      tokens.push({ kind: "code", value: raw.slice(1, -1) });
    }
    lastIndex = match.index + raw.length;
  }

  if (lastIndex < safe.length) {
    tokens.push({ kind: "text", value: safe.slice(lastIndex) });
  }
  return tokens;
}

const SanitizedMarkdownBody: React.FC<{ body: string }> = ({ body }) => {
  const tokens = parseSafeMarkdownInline(body);
  return (
    <p className="prose">
      {tokens.map((tok, idx) => {
        if (tok.kind === "strong") {
          return <strong key={idx}>{tok.value}</strong>;
        }
        if (tok.kind === "code") {
          return (
            <code key={idx} className="mono">
              {tok.value}
            </code>
          );
        }
        return <React.Fragment key={idx}>{tok.value}</React.Fragment>;
      })}
    </p>
  );
};

export interface DeclarativeUICardsProps {
  cards: UICardDTO[];
}

export const DeclarativeUICards: React.FC<DeclarativeUICardsProps> = ({
  cards,
}) => {
  if (cards.length === 0) {
    return (
      <p className="prose muted">
        No declarative plugin cards emitted for the active file.
      </p>
    );
  }

  return (
    <div className="stack-sm" data-testid="declarative-ui-cards">
      {cards.map((rawCard, idx) => {
        const card = sanitizeUICard(rawCard);
        return (
          <section
            key={`${card.kind}-${idx}`}
            className="ui-card"
            data-card-kind={card.kind}
            data-severity={card.severity ?? "info"}
          >
            <div className="row-between">
              <strong className="type-heading">{card.title}</strong>
              <span className="type-micro mono muted">{card.kind}</span>
            </div>

            {card.kind === "callout" && card.body !== undefined && (
              <p className="prose">{card.body}</p>
            )}

            {card.kind === "markdown-sanitized" && card.body !== undefined && (
              <SanitizedMarkdownBody body={card.body} />
            )}

            {card.kind === "key-value" && card.entries && (
              <dl className="kv-grid dl-reset">
                {card.entries.map((entry, eIdx) => (
                  <React.Fragment key={`${entry.key}-${eIdx}`}>
                    <dt className="kv-key">{entry.key}</dt>
                    <dd className="kv-val mono dd-reset">{entry.value}</dd>
                  </React.Fragment>
                ))}
              </dl>
            )}

            {card.kind === "metric-table" && card.columns && card.rows && (
              <table className="hairline-table">
                <thead>
                  <tr>
                    {card.columns.map((col, cIdx) => (
                      <th key={cIdx}>{col}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {card.rows.map((row, rIdx) => (
                    <tr key={rIdx}>
                      {row.map((cell, cIdx) => (
                        <td key={cIdx} className={cIdx > 0 ? "mono tnum" : undefined}>
                          {cell}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </section>
        );
      })}
    </div>
  );
};
