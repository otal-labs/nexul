import type { ComponentType } from "react";
import { type ColorValue, type StyleProp, Text, type TextStyle } from "react-native";

export interface GlyphProps {
  size?: number | undefined;
  color?: ColorValue | undefined;
  style?: StyleProp<TextStyle>;
  // Named only when the icon alone says something; every other glyph is hidden from a screen reader.
  "aria-label"?: string | undefined;
}

export type Glyph = ComponentType<GlyphProps>;

const glyph = (char: string): Glyph => {
  const NexulGlyph = ({ size = 24, color, style, "aria-label": label }: GlyphProps) => (
    <Text
      allowFontScaling={false}
      {...(label ? { role: "img" as const, "aria-label": label } : { "aria-hidden": true })}
      style={[
        style,
        color !== undefined && { color },
        { fontFamily: "Nexul Glyphs", fontWeight: "400", fontSize: size, lineHeight: size, width: size, height: size, includeFontPadding: false },
      ]}
    >
      {char}
    </Text>
  );
  return NexulGlyph;
};

// Written by scripts/buildGlyphs.py: everything below this line is replaced on the next run.
export const Activity = glyph("\ue038");
export const AllFilled = glyph("\uf51a");
export const AppWindow = glyph("\ue426");
export const ArrowDown = glyph("\ue042");
export const ArrowLeft = glyph("\ue048");
export const ArrowRightLeft = glyph("\ue417");
export const ArrowUp = glyph("\ue04a");
export const AtSign = glyph("\ue04e");
export const AutomationsFilled = glyph("\uf516");
export const Bell = glyph("\ue059");
export const BellOff = glyph("\ue05a");
export const BellRing = glyph("\ue224");
export const BoardBar = glyph("\uf51d");
export const BoardFilled = glyph("\uf50e");
export const BookOpen = glyph("\ue05f");
export const Bookmark = glyph("\ue060");
export const Bot = glyph("\ue1bb");
export const Box = glyph("\ue061");
export const Brain = glyph("\ue3c6");
export const Bug = glyph("\ue20c");
export const BuildingComplex = glyph("\ue290");
export const CalendarClock = glyph("\ue304");
export const CalendarDays = glyph("\ue2b9");
export const CalendarFilled = glyph("\uf514");
export const CalendarPlus = glyph("\ue2bc");
export const CalendarX = glyph("\ue2be");
export const ChatBar = glyph("\uf51c");
export const ChatFilled = glyph("\uf50d");
export const Check = glyph("\ue06c");
export const CheckBold = glyph("\uf510");
export const CheckCheck = glyph("\ue38e");
export const ChevronDown = glyph("\ue06d");
export const ChevronLeft = glyph("\ue06e");
export const ChevronRight = glyph("\ue06f");
export const ChevronUp = glyph("\ue070");
export const ChevronsUp = glyph("\ue074");
export const ChevronsUpDown = glyph("\ue211");
export const Circle = glyph("\ue076");
export const CircleAlert = glyph("\ue077");
export const CircleCheck = glyph("\ue226");
export const CircleCheckBig = glyph("\ue07c");
export const CircleDashed = glyph("\ue4b0");
export const CircleDot = glyph("\ue345");
export const CircleMinus = glyph("\ue07e");
export const CirclePause = glyph("\ue07f");
export const CirclePlay = glyph("\ue080");
export const CircleQuestionMark = glyph("\ue082");
export const CircleUser = glyph("\ue461");
export const CircleX = glyph("\ue084");
export const ClipboardCheck = glyph("\ue219");
export const Clock = glyph("\ue087");
export const CloudUpload = glyph("\ue091");
export const Code = glyph("\ue093");
export const ComputersFilled = glyph("\uf518");
export const Copy = glyph("\ue09e");
export const CornerDownRight = glyph("\ue0a2");
export const DatabaseBackup = glyph("\ue3ab");
export const DeploysBar = glyph("\uf51e");
export const DeploysFilled = glyph("\uf50f");
export const DocsFilled = glyph("\uf513");
export const Ellipsis = glyph("\ue0b6");
export const Equal = glyph("\ue1bd");
export const ExternalLink = glyph("\ue0b9");
export const Eye = glyph("\ue0ba");
export const FileArchive = glyph("\ue30d");
export const FilePen = glyph("\ue31f");
export const FilePenLine = glyph("\ue320");
export const FilePlus = glyph("\ue0c9");
export const FileSearch = glyph("\ue0cb");
export const FileText = glyph("\ue0cc");
export const Flag = glyph("\ue0d1");
export const FlaskConical = glyph("\ue0d5");
export const Folder = glyph("\ue0d7");
export const FolderLock = glyph("\ue336");
export const Gauge = glyph("\ue1bf");
export const GitBranch = glyph("\ue0e2");
export const GitMerge = glyph("\ue0e4");
export const GitPullRequest = glyph("\ue0e5");
export const GitPullRequestArrow = glyph("\ue555");
export const GitPullRequestClosed = glyph("\ue35a");
export const Globe = glyph("\ue0e8");
export const Hand = glyph("\ue1d7");
export const Hash = glyph("\ue0ef");
export const Headphones = glyph("\ue0f1");
export const History = glyph("\ue1f5");
export const ImageOff = glyph("\ue1c0");
export const Import = glyph("\ue22f");
export const Inbox = glyph("\ue0f7");
export const InboxBar = glyph("\uf51b");
export const InboxFilled = glyph("\uf50c");
export const KeyRound = glyph("\ue4a3");
export const Laptop = glyph("\ue1cd");
export const Layers = glyph("\ue529");
export const LayoutGrid = glyph("\ue0ff");
export const Lightbulb = glyph("\ue1c2");
export const Link2 = glyph("\ue103");
export const ListChecks = glyph("\ue1d0");
export const ListFilter = glyph("\ue460");
export const ListOrdered = glyph("\ue1d1");
export const ListTodo = glyph("\ue4c3");
export const ListTree = glyph("\ue408");
export const Loader = glyph("\ue109");
export const Lock = glyph("\ue10b");
export const LockKeyhole = glyph("\ue531");
export const LockKeyholeOpen = glyph("\ue532");
export const LogOut = glyph("\ue10e");
export const Mail = glyph("\ue10f");
export const MailClock = glyph("\ue73e");
export const MailX = glyph("\ue368");
export const MemoriesFilled = glyph("\uf517");
export const MessageCircleQuestionMark = glyph("\ue568");
export const MessageSquare = glyph("\ue117");
export const MessageSquareReply = glyph("\ue573");
export const MessagesSquare = glyph("\ue40d");
export const Mic = glyph("\ue118");
export const MicOff = glyph("\ue119");
export const Milestone = glyph("\ue298");
export const Minus = glyph("\ue11c");
export const MinusBold = glyph("\uf511");
export const Monitor = glyph("\ue11d");
export const MonitorSmartphone = glyph("\ue3a2");
export const Moon = glyph("\ue11e");
export const MoonStar = glyph("\ue410");
export const NotebookPen = glyph("\ue596");
export const OctagonPause = glyph("\ue21b");
export const Package = glyph("\ue129");
export const PackageCheck = glyph("\ue266");
export const Palette = glyph("\ue1dd");
export const Paperclip = glyph("\ue12d");
export const Pin = glyph("\ue259");
export const Play = glyph("\ue13c");
export const PlaysFilled = glyph("\uf515");
export const Plug = glyph("\ue37f");
export const Plus = glyph("\ue13d");
export const PriorityHigh = glyph("\uf50a");
export const PriorityLow = glyph("\uf508");
export const PriorityMedium = glyph("\uf509");
export const PriorityNone = glyph("\uf507");
export const PriorityUrgent = glyph("\uf50b");
export const QrCode = glyph("\ue1df");
export const Reply = glyph("\ue22a");
export const Rocket = glyph("\ue286");
export const Rss = glyph("\ue14a");
export const RunnersFilled = glyph("\uf519");
export const ScrollText = glyph("\ue45f");
export const Search = glyph("\ue151");
export const Send = glyph("\ue152");
export const Server = glyph("\ue153");
export const Settings = glyph("\ue154");
export const SettingsFilled = glyph("\uf512");
export const Shapes = glyph("\ue4b3");
export const Share2 = glyph("\ue156");
export const ShieldAlert = glyph("\ue1fe");
export const ShieldCheck = glyph("\ue1ff");
export const ShieldQuestionMark = glyph("\ue40e");
export const Siren = glyph("\ue2ef");
export const Skull = glyph("\ue221");
export const SlidersHorizontal = glyph("\ue29a");
export const Smartphone = glyph("\ue163");
export const Smile = glyph("\ue164");
export const Sparkles = glyph("\ue412");
export const SquareKanban = glyph("\ue170");
export const SquareTerminal = glyph("\ue20a");
export const Star = glyph("\ue176");
export const StatusBacklog = glyph("\uf500");
export const StatusCancelled = glyph("\uf506");
export const StatusDone = glyph("\uf505");
export const StatusProgress = glyph("\uf502");
export const StatusReview = glyph("\uf503");
export const StatusTesting = glyph("\uf504");
export const StatusTodo = glyph("\uf501");
export const Sun = glyph("\ue178");
export const SunMoon = glyph("\ue2b2");
export const Ticket = glyph("\ue20f");
export const Timer = glyph("\ue1e0");
export const Trash2 = glyph("\ue18e");
export const TriangleAlert = glyph("\ue193");
export const UserCheck = glyph("\ue1a0");
export const UserPlus = glyph("\ue1a2");
export const UserRoundCheck = glyph("\ue469");
export const Users = glyph("\ue1a4");
export const Webhook = glyph("\ue374");
export const WifiOff = glyph("\ue1af");
export const Workflow = glyph("\ue425");
export const Wrench = glyph("\ue1b1");
export const X = glyph("\ue1b2");
export const Zap = glyph("\ue1b4");
