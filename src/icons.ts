// Every icon in the UI comes from Reicon through `Icon` (DESIGN.md › 图标):
// an 18px glyph in a transparent 24 × 24 box with a 1.5px stroke on screen.
import { html } from "htm/preact";
import type { IconComponent } from "reicon-preact/createIcon";
import Add from "reicon-preact/icons/Add";
import AlertCircle from "reicon-preact/icons/AlertCircle";
import ArrowUp from "reicon-preact/icons/ArrowUp";
import ArrowUpRight from "reicon-preact/icons/ArrowUpRight";
import Backward15Seconds from "reicon-preact/icons/Backward15Seconds";
import BookOpen from "reicon-preact/icons/BookOpen";
import Box from "reicon-preact/icons/Box";
import Bulb from "reicon-preact/icons/Bulb";
import Category from "reicon-preact/icons/Category";
import ChatRoundDots from "reicon-preact/icons/ChatRoundDots";
import Check from "reicon-preact/icons/Check";
import CheckCircle from "reicon-preact/icons/CheckCircle";
import Checklist from "reicon-preact/icons/Checklist";
import ChevronDown from "reicon-preact/icons/ChevronDown";
import ChevronLeft from "reicon-preact/icons/ChevronLeft";
import ChevronRight from "reicon-preact/icons/ChevronRight";
import ChevronUp from "reicon-preact/icons/ChevronUp";
import ClipboardImport from "reicon-preact/icons/ClipboardImport";
import Cloud from "reicon-preact/icons/Cloud";
import Copy from "reicon-preact/icons/Copy";
import Cpu from "reicon-preact/icons/Cpu";
import DocumentText from "reicon-preact/icons/DocumentText";
import Download from "reicon-preact/icons/Download";
import Edit2 from "reicon-preact/icons/Edit2";
import FaceSmile from "reicon-preact/icons/FaceSmile";
import Folder from "reicon-preact/icons/Folder";
import FolderAdd from "reicon-preact/icons/FolderAdd";
import FolderMinus from "reicon-preact/icons/FolderMinus";
import FolderMove from "reicon-preact/icons/FolderMove";
import Forward15Seconds from "reicon-preact/icons/Forward15Seconds";
import Gallery from "reicon-preact/icons/Gallery";
import Github from "reicon-preact/icons/Github";
import Globe from "reicon-preact/icons/Globe";
import History from "reicon-preact/icons/History";
import Hierarchy2 from "reicon-preact/icons/Hierarchy2";
import InboxIn from "reicon-preact/icons/InboxIn";
import InfoCircle from "reicon-preact/icons/InfoCircle";
import Key from "reicon-preact/icons/Key";
import Laptop from "reicon-preact/icons/Laptop";
import Loader from "reicon-preact/icons/Loader";
import Maximize from "reicon-preact/icons/Maximize";
import MessageQuestion from "reicon-preact/icons/MessageQuestion";
import MessageText2 from "reicon-preact/icons/MessageText2";
import Microphone from "reicon-preact/icons/Microphone";
import Minimize from "reicon-preact/icons/Minimize";
import More from "reicon-preact/icons/More";
import Palette2 from "reicon-preact/icons/Palette2";
import Pause from "reicon-preact/icons/Pause";
import PenSparkle from "reicon-preact/icons/PenSparkle";
import Playlist from "reicon-preact/icons/Playlist";
import Play from "reicon-preact/icons/Play";
import Plug from "reicon-preact/icons/Plug";
import Record from "reicon-preact/icons/Record";
import Restart from "reicon-preact/icons/Restart";
import Scan from "reicon-preact/icons/Scan";
import Scissors from "reicon-preact/icons/Scissors";
import Search from "reicon-preact/icons/Search";
import Settings2 from "reicon-preact/icons/Settings2";
import ShieldCheck from "reicon-preact/icons/ShieldCheck";
import Shuffle from "reicon-preact/icons/Shuffle";
import Soundwave from "reicon-preact/icons/Soundwave";
import Stop from "reicon-preact/icons/Stop";
import Sparkles from "reicon-preact/icons/Sparkles";
import Subtitles from "reicon-preact/icons/Subtitles";
import Tag from "reicon-preact/icons/Tag";
import Target from "reicon-preact/icons/Target";
import Trash2 from "reicon-preact/icons/Trash2";
import Undo from "reicon-preact/icons/Undo";
import Upload from "reicon-preact/icons/Upload";
import User from "reicon-preact/icons/User";
import UserAdd from "reicon-preact/icons/UserAdd";
import UserCheck from "reicon-preact/icons/UserCheck";
import UserX from "reicon-preact/icons/UserX";
import Users from "reicon-preact/icons/Users";
import VolumeHigh from "reicon-preact/icons/VolumeHigh";
import X from "reicon-preact/icons/X";
import XCircle from "reicon-preact/icons/XCircle";

export type IconType = IconComponent;

export const I = {
  library: Microphone, playlist: Playlist, ask: ChatRoundDots, todos: Checklist, voices: Soundwave, settings: Settings2,
  person: Users, merge: Users, newVoice: UserAdd, yes: UserCheck, no: UserX, scan: Scan, target: Target,
  face: FaceSmile, photo: Gallery, color: Palette2, shuffle: Shuffle, words: BookOpen,
  paste: ClipboardImport, undo: Undo, tag: Tag, kinds: Category, models: Cpu, asr: Subtitles, local: Laptop, cloud: Cloud,
  website: Globe, github: Github, releases: History, privacy: ShieldCheck,
  key: Key, external: ArrowUpRight, user: User, builtin: Box, download: Download,
  search: Search, more: More, back: ChevronLeft, sub: ChevronRight, down: ChevronDown, up: ChevronUp,
  play: Play, pause: Pause, back15: Backward15Seconds, ahead15: Forward15Seconds,
  stop: Stop, speaker: VolumeHigh,
  branches: Hierarchy2, expand: Maximize, shrink: Minimize,
  add: Add, rename: Edit2, redo: Restart, export: Upload, folder: Folder, newFolder: FolderAdd, unfile: FolderMinus, moveInto: FolderMove, inbox: InboxIn, split: Scissors, agent: Plug,
  copy: Copy, trash: Trash2, close: X, send: ArrowUp, ai: Sparkles, note: DocumentText,
  sprout: Bulb, critique: MessageText2, interrogate: MessageQuestion, polish: PenSparkle,
  open: Record, done: CheckCircle, check: Check, alert: AlertCircle, info: InfoCircle, error: XCircle, loader: Loader,
} satisfies Record<string, IconType>;

// Reicon strokes are drawn on a 24 grid (1.5 by default); at 18px they shrink
// to 0.75×, so 2 on the grid is 1.5px on screen. Filled icons have no stroke.
const SIZE = 18;
const STROKE = 2;

export function Icon({ of, filled, spin, label }: { of: IconType; filled?: boolean; spin?: boolean; label?: string }) {
  return html`<span class=${"icon" + (spin ? " spin" : "")} role=${label ? "img" : undefined} aria-label=${label} aria-hidden=${label ? undefined : "true"}>
    <${of} size=${SIZE} weight=${filled ? "Filled" : "Outline"} strokeWidth=${filled ? undefined : STROKE} />
  </span>`;
}
