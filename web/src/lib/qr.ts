/** Four squares of white all around: without them a camera doesn't see where the code begins. */
export const QUIET = 4;

/** The dark squares as one path, a run at a time, and how many squares wide the whole is with its quiet zone. */
export function qrPath(rows: readonly string[]): { d: string; size: number } {
  let d = "";
  rows.forEach((row, y) => { for (const m of row.matchAll(/1+/g)) d += `M${m.index + QUIET} ${y + QUIET}h${m[0].length}v1h-${m[0].length}z`; });
  return { d, size: rows.length + 2 * QUIET };
}
