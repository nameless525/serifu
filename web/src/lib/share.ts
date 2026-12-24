/**
 * Keeps old objects where nothing changed, so a refetch of a page only touches the
 * rows that really differ. Objects with an `id`, `n` or `key` in a list are matched by it.
 */
const idOf = (v: unknown) => {
  const o = v as { id?: unknown; key?: unknown; n?: unknown; card?: { id?: unknown }; ep?: unknown } | null;
  if (!o || typeof o !== "object") return undefined;
  return o.key ?? o.id ?? o.n ?? (o.card ? `${o.card.id}/${o.ep}` : o.ep);
};
export function share<T>(a: T, b: T): T {
  if (Object.is(a, b) || typeof a !== "object" || typeof b !== "object" || !a || !b) return Object.is(a, b) ? a : b;
  if (Array.isArray(a) !== Array.isArray(b)) return b;
  if (Array.isArray(a) && Array.isArray(b)) {
    const by = new Map(a.map((v) => [idOf(v), v]));
    let same = a.length === b.length;
    const out = b.map((v, i) => {
      const k = idOf(v);
      const r = share(k === undefined ? a[i] : by.get(k), v);
      if (r !== a[i]) same = false;
      return r;
    });
    return same ? a : (out as T);
  }
  const x = a as Record<string, unknown>;
  const y = b as Record<string, unknown>;
  const keys = Object.keys(y);
  let same = keys.length === Object.keys(x).length;
  const out: Record<string, unknown> = {};
  for (const k of keys) {
    out[k] = k in x ? share(x[k], y[k]) : y[k];
    if (!(k in x) || out[k] !== x[k]) same = false;
  }
  return same ? a : (out as T);
}
