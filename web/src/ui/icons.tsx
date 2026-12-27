/** Every icon outside the player. A 24 grid, two-unit lines, square ends, to sit beside Encode Sans. */
import type { JSX } from "solid-js";
import { guest, phone } from "../lib/platform";

const I = (p: { d: string; fill?: boolean; children?: JSX.Element }) => (
  <svg class={p.fill ? "i fill" : "i"} viewBox="0 0 24 24" aria-hidden="true"><path d={p.d} />{p.children}</svg>
);
export const HomeIcon = () => <I d="M4 11 12 4l8 7v9h-5.5v-6h-5v6H4z" />;
export const BrowseIcon = () => <I d="M4 4h6.5v6.5H4zM13.5 4H20v6.5h-6.5zM4 13.5h6.5V20H4zM13.5 13.5H20V20h-6.5z" />;
export const WeekIcon = () => <I d="M4 6h16v14H4zM4 10.5h16M8.5 3v4.5M15.5 3v4.5" />;
export const LibraryIcon = () => <I d="M5 4v16M10 4v16M14.5 5l5 14.5" />;
export const SettingsIcon = () => <I d="M3 7.5h9M18 7.5h3M3 16.5h3M12 16.5h9M15 4.5v6M9 13.5v6" />;
export const SearchIcon = () => <I d="M10.5 4a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13zM15.5 15.5 21 21" />;
export const BackIcon = () => <I d="M14.5 5 7.5 12l7 7" />;
export const ForwardIcon = () => <I d="m9.5 5 7 7-7 7" />;
export const DownIcon = () => <I d="M12 3.5v12M6.5 10l5.5 5.5L17.5 10M4.5 20.5h15" />;
export const DownDoneIcon = () => <I d="m6 9.5 4.5 4.5L18.5 5M4.5 20.5h15" />;
export const DownFailIcon = () => <I d="M12 4v9.5M12 16v1M4.5 20.5h15" />;
export const CheckIcon = () => <I d="m4.5 12.5 5 5L19.5 7" />;
export const PlusIcon = () => <I d="M12 5v14M5 12h14" />;
export const StarIcon = (p: { on?: boolean }) => <I fill={p.on} d="m12 3.8 2.5 5.4 5.9.7-4.4 4 1.2 5.8-5.2-2.9-5.2 2.9 1.2-5.8-4.4-4 5.9-.7z" />;
export const KeepIcon = (p: { on?: boolean }) => <I fill={p.on} d="M6.5 4h11v16L12 15.8 6.5 20z" />;
export const GridIcon = () => <I d="M4 5h7v5.5H4zM13 5h7v5.5h-7zM4 13.5h7V19H4zM13 13.5h7V19h-7z" />;
export const RowsIcon = () => <I d="M4 6h16M4 12h16M4 18h16" />;
export const FolderIcon = () => <I d="M3.5 5.5h6l2 2.5h9v11h-17z" />;
export const TrashIcon = () => <I d="M4 6.5h16M9 6.5V4h6v2.5M6 6.5 7 20h10l1-13.5" />;
export const RetryIcon = () => <I d="M19 8.5A8 8 0 1 0 20 13M19.5 3.5v5.5H14" />;
export const StopIcon = () => <I fill d="M6 6h12v12H6z" />;
export const OutIcon = () => <I d="M13.5 4H20v6.5M20 4l-9 9M9 5H4v15h15v-5" />;
/** For a finished download: to its folder, on a phone out to other apps, and to a guest. */
export const RevealIcon = guest ? DownIcon : phone ? OutIcon : FolderIcon;
export const CloseIcon = () => <I d="m5.5 5.5 13 13M18.5 5.5l-13 13" />;
export const MoreIcon = () => <svg class="i dot" viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.9" /><circle cx="12" cy="12" r="1.9" /><circle cx="19" cy="12" r="1.9" /></svg>;
export const PlayIcon = () => <svg class="i dot" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 3.5v17L20.5 12z" /></svg>;
export const ClockIcon = () => <I d="M12 4a8 8 0 1 1 0 16 8 8 0 0 1 0-16zM12 7.5V12l3 2.5" />;
export const QuoteIcon = () => <I d="M4 5h16v11h-8.5L7 20v-4H4zM8 9h8M8 12.5h5" />;
export const ThemeIcon = () => <I d="M12 4a8 8 0 1 1 0 16 8 8 0 0 1 0-16zM12 4v16M15 5v14M18 7v10" />;
export const EyeIcon = () => <I d="M2.5 12C5 7.8 8.2 5.7 12 5.7s7 2.1 9.5 6.3c-2.5 4.2-5.7 6.3-9.5 6.3S5 16.2 2.5 12zM12 9.2a2.8 2.8 0 1 1 0 5.6 2.8 2.8 0 0 1 0-5.6z" />;
export const KeysIcon = () => <I d="M3 6h18v12H3zM6.5 10h1M10.5 10h1M14.5 10h1M8 14h8" />;
export const VoiceIcon = () => <I d="M12 3.5a2.7 2.7 0 0 1 2.7 2.7v5a2.7 2.7 0 0 1-5.4 0v-5A2.7 2.7 0 0 1 12 3.5zM6 11a6 6 0 0 0 12 0M12 17v3.5" />;
export const ChecksIcon = () => <I d="m2.5 12.5 4.5 5L16 7M12 16.5l1 1L22 7" />;
export const SortIcon = () => <I d="M7 4v15.5M3 15.5l4 4 4-4M14 6h7M14 12h5M14 18h3" />;
