/** Words for times and lengths. Pure, so it can be tested; `now` is always unix seconds. */

const fmt = new Map<string, Intl.DateTimeFormat>();
function format(at: number, key: string, opt: Intl.DateTimeFormatOptions): string {
  let f = fmt.get(key);
  if (!f) fmt.set(key, (f = new Intl.DateTimeFormat(undefined, opt)));
  return f.format(at * 1000).replace(/\u202f/g, "\u00a0");
}

/** "18:30" or "6:30 PM", as this computer writes it. */
export const clockTime = (at: number) => format(at, "t", { hour: "numeric", minute: "2-digit" });
export const weekday = (at: number) => format(at, "w", { weekday: "long" });
export const dayMonth = (at: number) => format(at, "d", { day: "numeric", month: "long" });
const fullDate = (at: number) => format(at, "y", { day: "numeric", month: "long", year: "numeric" });

/** Media time: "12:41", "1:02:03". */
export function mediaTime(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600);
  const m = Math.floor(s / 60) % 60;
  const ss = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

/** "45 min", "2 h", "1 h 30". */
export function length(min: number): string {
  const m = Math.max(0, Math.round(min));
  if (m < 60) return `${m} min`;
  return m % 60 ? `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, "0")}` : `${m / 60} h`;
}

/** Midnight at the start of the day holding `at`, `add` days later. Safe over clock changes. */
export function dayStart(at: number, add = 0): number {
  const d = new Date(at * 1000);
  return Math.floor(new Date(d.getFullYear(), d.getMonth(), d.getDate() + add).getTime() / 1000);
}
/** Midnight on the Monday of the week holding `at`. */
export const weekStart = (at: number) => dayStart(at, -((new Date(at * 1000).getDay() + 6) % 7));
/** Whole days between two instants on the calendar, positive when `at` is later. */
export const daysApart = (at: number, now: number) => Math.round((dayStart(at) - dayStart(now)) / 86400);

/** Past: "just now", "20 min ago", "this morning", "last night", "yesterday", "Tuesday", "12 May". */
export function ago(at: number, now: number): string {
  const s = now - at;
  if (s < 90) return "just now";
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  const days = daysApart(at, now);
  const hour = new Date(at * 1000).getHours();
  const nowHour = new Date(now * 1000).getHours();
  if (days === 0) {
    if (hour < 4) return nowHour < 5 ? `${Math.round(s / 3600)} h ago` : "last night";
    if (s < 4 * 3600) return `${Math.round(s / 3600)} h ago`;
    return hour < 12 ? "this morning" : hour < 18 ? "this afternoon" : "this evening";
  }
  if (days === -1) return hour >= 18 ? "last night" : "yesterday";
  if (days > -7) return weekday(at);
  return new Date(at * 1000).getFullYear() === new Date(now * 1000).getFullYear() ? dayMonth(at) : fullDate(at);
}
/** The same, for the middle of a sentence: "on Tuesday", "on 12 May". */
export function agoIn(at: number, now: number): string {
  const w = ago(at, now);
  return daysApart(at, now) < -1 ? `on ${w}` : w;
}

/** Future: "in 40 min", "in 4 h 10", "tomorrow at 18:30", "Friday at 18:30", "12 January". */
export function until(at: number, now: number): string {
  const s = at - now;
  if (s <= 0) return "out now";
  if (s < 90) return "in a minute";
  const days = daysApart(at, now);
  if (days === 0 || s < 8 * 3600) return `in ${length(s / 60)}`;
  if (days === 1) return `tomorrow at ${clockTime(at)}`;
  if (days < 7) return `${weekday(at)} at ${clockTime(at)}`;
  return new Date(at * 1000).getFullYear() === new Date(now * 1000).getFullYear() ? dayMonth(at) : fullDate(at);
}

const words = ["no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"];
/** Small numbers as words inside a sentence. */
export const count = (n: number) => words[n] ?? String(n);
export const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`;

/** "1.2 GB" */
export function size(bytes: number): string {
  if (bytes < 1e6) return `${Math.max(1, Math.round(bytes / 1e3))} KB`;
  if (bytes < 1e9) return `${Math.round(bytes / 1e6)} MB`;
  return `${(bytes / 1e9).toFixed(1)} GB`;
}
