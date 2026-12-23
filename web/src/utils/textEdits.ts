export interface LSPPositionLike {
  line: number;
  character: number;
}

export interface LSPRangeLike {
  start: LSPPositionLike;
  end: LSPPositionLike;
}

export interface TextEditLike {
  file?: string;
  range: LSPRangeLike;
  newText: string;
}

/**
 * Computes UTF-16 character offset for a 0-indexed LSP (line, character) position.
 */
function lineStarts(text: string): number[] {
  const starts = [0];
  for (let i = 0; i < text.length; i++) {
    if (text.charCodeAt(i) === 10) {
      starts.push(i + 1);
    }
  }
  return starts;
}

function positionToOffset(
  text: string,
  starts: number[],
  pos: LSPPositionLike,
): number {
  if (starts.length === 0) return 0;
  const lineIdx = Math.max(0, Math.min(starts.length - 1, pos.line));
  const lineStart = starts[lineIdx];
  const lineEnd =
    lineIdx + 1 < starts.length
      ? Math.max(lineStart, starts[lineIdx + 1] - 1)
      : text.length;
  // Ignore trailing \r on CRLF lines when clamping character index
  const cleanEnd =
    lineEnd > lineStart && text.charCodeAt(lineEnd - 1) === 13
      ? lineEnd - 1
      : lineEnd;
  const charIdx = Math.max(0, pos.character);
  return Math.min(cleanEnd, lineStart + charIdx);
}

/**
 * Applies one or more LSP TextEdits using exact 0-indexed (line, character) ranges.
 * Edits are sorted in reverse offset order so earlier ranges remain valid.
 */
export function applyLSPTextEdits(
  content: string,
  edits: readonly TextEditLike[],
): string {
  if (edits.length === 0) return content;
  const starts = lineStarts(content);
  const resolved = edits
    .map((edit) => {
      const from = positionToOffset(content, starts, edit.range.start);
      const to = positionToOffset(content, starts, edit.range.end);
      return {
        from: Math.min(from, to),
        to: Math.max(from, to),
        newText: edit.newText,
      };
    })
    .sort((a, b) => b.from - a.from || b.to - a.to);

  let next = content;
  for (const edit of resolved) {
    next = next.slice(0, edit.from) + edit.newText + next.slice(edit.to);
  }
  return next;
}

/**
 * Parses promptRef formats like:
 * - "SKILL.md:L10"
 * - "SKILL.md:L10:C3"
 * - "SKILL.md:10:2-10:15"
 * - "L7:C3-L7:C24"
 * into a file path (if specified) and 1-indexed line number.
 */
export function parsePromptRef(ref: string): { file?: string; line?: number } {
  const trimmed = ref.trim();
  if (!trimmed) return {};

  const fileLineMatch = trimmed.match(/^([^:\s]+):L?(\d+)/i);
  if (fileLineMatch) {
    const line = Number.parseInt(fileLineMatch[2], 10);
    return {
      file: fileLineMatch[1],
      line: Number.isFinite(line) && line >= 1 ? line : undefined,
    };
  }

  const lineOnlyMatch = trimmed.match(/^L?(\d+)(?::C?\d+)?/i);
  if (lineOnlyMatch) {
    const line = Number.parseInt(lineOnlyMatch[1], 10);
    return {
      line: Number.isFinite(line) && line >= 1 ? line : undefined,
    };
  }

  return { file: trimmed };
}
