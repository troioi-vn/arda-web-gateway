import type { CSSProperties, ReactNode } from "react";

type AnsiState = {
  bold: boolean;
  fg: string | null;
  bg: string | null;
};

const ANSI_FG_COLORS: Record<number, string> = {
  30: "#0f0f0f",
  31: "#e06c75",
  32: "#98c379",
  33: "#e5c07b",
  34: "#61afef",
  35: "#c678dd",
  36: "#56b6c2",
  37: "#d7dae0",
  90: "#5c6370",
  91: "#f7768e",
  92: "#9ece6a",
  93: "#e0af68",
  94: "#7aa2f7",
  95: "#bb9af7",
  96: "#7dcfff",
  97: "#f4f4f8",
};

const ANSI_BG_COLORS: Record<number, string> = {
  40: "#0f0f0f",
  41: "#742f3b",
  42: "#39522f",
  43: "#5f4f2d",
  44: "#2f4662",
  45: "#4d3562",
  46: "#2f575d",
  47: "#b9bec8",
  100: "#434852",
  101: "#9e4b5a",
  102: "#557749",
  103: "#8b7545",
  104: "#4f668d",
  105: "#6f568f",
  106: "#4b7b80",
  107: "#d9dde5",
};

const ANSI_RESET_STATE: AnsiState = { bold: false, fg: null, bg: null };

export function renderAnsi(line: string): ReactNode {
  const matches = [...line.matchAll(/\x1b\[([0-9;]*)m/g)];
  if (matches.length === 0) {
    return line;
  }

  const parts: ReactNode[] = [];
  let cursor = 0;
  let state: AnsiState = { ...ANSI_RESET_STATE };

  for (let i = 0; i < matches.length; i += 1) {
    const match = matches[i];
    const matchText = match[0];
    const matchIndex = match.index ?? -1;
    if (matchIndex < cursor) {
      continue;
    }

    const chunk = line.slice(cursor, matchIndex);
    if (chunk) {
      parts.push(
        <span key={`chunk-${i}-${cursor}`} style={ansiStateToStyle(state)}>
          {chunk}
        </span>,
      );
    }

    state = applyAnsiCodes(state, match[1] ?? "");
    cursor = matchIndex + matchText.length;
  }

  const tail = line.slice(cursor);
  if (tail) {
    parts.push(
      <span key={`tail-${cursor}`} style={ansiStateToStyle(state)}>
        {tail}
      </span>,
    );
  }

  return <>{parts}</>;
}

function applyAnsiCodes(current: AnsiState, codesRaw: string): AnsiState {
  const next: AnsiState = { ...current };
  const codes =
    codesRaw.trim().length === 0
      ? [0]
      : codesRaw
          .split(";")
          .map((part) => Number(part))
          .filter((code) => Number.isInteger(code));

  for (const code of codes) {
    if (code === 0) {
      next.bold = false;
      next.fg = null;
      next.bg = null;
      continue;
    }

    if (code === 1) {
      next.bold = true;
      continue;
    }

    if (code === 22) {
      next.bold = false;
      continue;
    }

    if (code === 39) {
      next.fg = null;
      continue;
    }

    if (code === 49) {
      next.bg = null;
      continue;
    }

    if (ANSI_FG_COLORS[code]) {
      next.fg = ANSI_FG_COLORS[code];
      continue;
    }

    if (ANSI_BG_COLORS[code]) {
      next.bg = ANSI_BG_COLORS[code];
    }
  }

  return next;
}

function ansiStateToStyle(state: AnsiState): CSSProperties {
  return {
    color: state.fg ?? undefined,
    backgroundColor: state.bg ?? undefined,
    fontWeight: state.bold ? 700 : undefined,
  };
}
