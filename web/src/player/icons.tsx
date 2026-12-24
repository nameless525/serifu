/** The signs only the player needs, drawn like ui/icons.tsx. What plays is filled, the rest is lines. */
import type { JSX } from "solid-js";

const I = (p: { d?: string; fill?: boolean; children?: JSX.Element }) => (
  <svg class={p.fill ? "i dot" : "i"} viewBox="0 0 24 24" aria-hidden="true"><path d={p.d} />{p.children}</svg>
);
export const PauseIcon = () => <I fill d="M6 4h4v16H6zM14 4h4v16h-4z" />;
export const NextIcon = () => <I fill d="M5 5v14l10.5-7zM17 5h2.4v14H17z" />;
export const PrevIcon = () => <I fill d="M19 5v14L8.5 12zM4.6 5H7v14H4.6z" />;
/** An arrow that turns back or ahead around the seconds. */
const Ten = (p: { d: string }) => <I d={p.d}><text x="12" y="15.9" text-anchor="middle" font-size="8.5" font-weight="700" fill="currentColor" stroke="none">10</text></I>;
export const BackTenIcon = () => <Ten d="M9.5 1.8 6.3 5l3.2 3.2M6.5 5H12a8 8 0 1 1-8 8" />;
export const AheadTenIcon = () => <Ten d="M14.5 1.8 17.7 5l-3.2 3.2M17.5 5H12a8 8 0 1 0 8 8" />;
export const VolumeIcon = (p: { level: 0 | 1 | 2 }) => (
  <I d="M3.5 9.3v5.4h3.7l5.3 4.2V5.1L7.2 9.3z">
    <path d={p.level === 0 ? "m16 9.5 5 5m0-5-5 5" : p.level === 1 ? "M15.7 9a4.5 4.5 0 0 1 0 6" : "M15.7 9a4.5 4.5 0 0 1 0 6M18.4 6.3a8.3 8.3 0 0 1 0 11.4"} />
  </I>
);
export const SubsIcon = (p: { off?: boolean }) => <I d={p.off ? "M8 5h13v14h-1M16 19H3V5h1M7 14.5h4M3 2.5 20.5 21.5" : "M3 5h18v14H3zM6.5 14.5h6M15 14.5h2.5"} />;
export const SpeedIcon = () => <I d="M5.2 18.5a9 9 0 1 1 13.6 0M12 14l4-5.5" />;
export const ScriptIcon = () => <I d="M4 5.5h16M4 10h9M4 14.5h16M4 19h11" />;
export const FullIcon = (p: { on: boolean }) => <I d={p.on ? "M9.5 4v5.5H4M14.5 20v-5.5H20M14.5 4v5.5H20M9.5 20v-5.5H4" : "M4 9.5V4h5.5M20 14.5V20h-5.5M14.5 4H20v5.5M9.5 20H4v-5.5"} />;
export const PipIcon = () => <I d="M10 19H3V5h18v5.5M13 13.5h8V19h-8z" />;
export const PictureIcon = () => <I d="M3.5 7H8l1.5-2.5h5L16 7h4.5v12.5h-17zM12 10a3.2 3.2 0 1 1 0 6.4 3.2 3.2 0 0 1 0-6.4z" />;
export const NightIcon = () => <I d="M10 4a8.2 8.2 0 1 0 10 10A7.5 7.5 0 0 1 10 4z" />;
export const SleepIcon = () => <I d="M12 4a8 8 0 1 1 0 16 8 8 0 0 1 0-16zM9.5 9.5h5v5h-5z" />;
export const KeysIcon = () => <I d="M2.5 6h19v12h-19zM6 10h1.5M10 10h1.5M14 10h1.5M17.5 10H18M7 14.5h10" />;
