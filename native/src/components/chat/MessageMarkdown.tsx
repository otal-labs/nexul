import { router, type Href } from "expo-router";
import { useMemo, useState } from "react";
import { Linking } from "react-native";
import { EnrichedMarkdownText, type MarkdownStyle } from "react-native-enriched-markdown";
import { useCSSVariable } from "uniwind";

import { formatDiscordTime, hasRelativeTime, splitDiscordTimes } from "@nexul/client-core/discordTime";
import { tokenizeMessageText } from "@nexul/client-core/messageText";
import type { Area } from "@nexul/client-core/permissions";

import { DiscordTimePopover, type OpenTime } from "@/components/chat/DiscordTimePopover";
import { Text } from "@/components/ui/text";
import { areaAccessNow } from "@/hooks/WorkspaceHooks";
import { haptics } from "@/lib/haptics";
import { cn } from "@/lib/utils";
import { useClockStore } from "@/stores/clockStore";
import { useSessionStore } from "@/stores/sessionStore";

// The viewer's areas, undefined until their role loads.
type AreaCheck = ((area: Area) => boolean) | undefined;

const sans = "Inter";
const display = "Inter Display";
const mono = "JetBrains Mono";

// Where the text stands: someone's message, your own in its bubble, or a page to read (a doc, a ticket, a note).
export type Prose = "message" | "own" | "reader";

const MENTION_LINK = "nexul-mention:";

// The native renderer cannot read the stylesheet, so it takes the same tokens as values.
const useMarkdownStyle = (prose: Prose): MarkdownStyle => {
  const tokens = useCSSVariable([
    "--color-foreground",
    "--color-soft-foreground",
    "--color-muted-foreground",
    "--color-border",
    "--color-card",
    "--color-secondary",
    "--color-brand",
    "--color-brand-foreground",
    "--color-input",
  ]);
  const key = tokens.join("|");
  return useMemo(() => {
    const [ink = "", soft = "", muted = "", line = "", card = "", chip = "", brand = "", onBrand = "", input = ""] = key.split("|");
    const reader = prose === "reader";
    const color = prose === "own" ? ink : soft;
    const gap = reader ? 12 : 8;
    const body = { fontFamily: sans, fontSize: 16, lineHeight: reader ? 24 : 23, color, marginBottom: gap };
    const small = { fontFamily: sans, fontWeight: "600", fontSize: 16, lineHeight: 24, color: ink, marginTop: reader ? 8 : 0, marginBottom: 4 };
    const title = (fontSize: number, lineHeight: number) => ({ ...small, fontFamily: display, fontSize, lineHeight, marginTop: 20, marginBottom: 8 });
    const box = { borderColor: line, borderRadius: 14, marginBottom: gap };
    return {
      paragraph: body,
      h1: reader ? title(24, 30) : { ...small, fontSize: 18 },
      h2: reader ? title(20, 26) : { ...small, fontSize: 17 },
      h3: reader ? { ...small, fontSize: 17 } : small,
      h4: small,
      h5: small,
      h6: { ...small, color: muted },
      strong: { color: ink },
      em: { color },
      link: { color: ink, underline: true },
      linkVariants: { [`^${MENTION_LINK}`]: { color: brand, underline: false } },
      list: { ...body, bulletColor: muted, markerColor: muted, itemSpacing: reader ? 8 : 4 },
      blockquote: { ...body, color: muted, borderColor: input, borderWidth: 2, gapWidth: 12, backgroundColor: "transparent" },
      code: { fontFamily: mono, fontSize: 14, color: ink, backgroundColor: prose === "own" ? card : chip, borderColor: "transparent" },
      codeBlock: { ...box, fontFamily: mono, fontSize: 13, lineHeight: 20, color: ink, backgroundColor: card, borderWidth: 0, padding: 14, marginTop: reader ? 16 : 6, marginBottom: reader ? 20 : gap },
      table: {
        ...box,
        fontFamily: sans,
        fontSize: 14,
        lineHeight: 20,
        color,
        headerTextColor: ink,
        headerBackgroundColor: card,
        rowEvenBackgroundColor: "transparent",
        rowOddBackgroundColor: "transparent",
        borderWidth: 1,
      },
      thematicBreak: { color: line, height: 1 },
      // The web's box: an outline, filled with the ember once ticked; the line keeps its own colour.
      taskList: { checkboxSize: 20, checkboxBorderRadius: 6, borderColor: input, checkedColor: brand, checkmarkColor: onBrand, checkedTextColor: color, checkedStrikethrough: false },
      image: { borderRadius: 14, marginBottom: gap },
      inlineImage: { size: 16 },
      math: { color: ink, backgroundColor: card, marginBottom: gap },
      inlineMath: { color: ink },
    };
  }, [key, prose]);
};

// Web doc, episode and ticket pages under a workspace slug, which a ticket key needs, and a mention's own /docs/<id> or /tickets/<id>.
// A ticket or episode is only in-app for a viewer who has its tab; for anyone else it is the web page, which says what they may see.
const inAppRoute = (path: string, canRead: AreaCheck): Href | null => {
  const doc = /^(?:\/[a-z0-9-]+\/docs\/(?:[^/?#]+\/)?|\/docs\/)([^/?#]+)(?=[?#]|$)/.exec(path);
  if (doc?.[1]) return `/more/docs/${doc[1]}`;
  const episode = /^(?:\/[a-z0-9-]+)?\/stacks\/([^/?#]+)\/episodes\/([^/?#]+)(?=[?#]|$)/.exec(path);
  if (episode?.[1] && episode[2]) {
    if (!canRead?.("stacks")) return null;
    return { pathname: "/deploys/stack/[id]/episodes/[episodeId]", params: { id: episode[1], episodeId: episode[2] } };
  }
  const ticket = /^(?:\/([a-z0-9-]+))?\/tickets\/([^/?#]+)(?=[?#]|$)/.exec(path);
  if (!ticket?.[2] || !canRead?.("tickets")) return null;
  if (ticket[1]) return { pathname: "/board/ticket/[id]", params: { id: ticket[2], workspace: ticket[1] } };
  return `/board/ticket/${ticket[2]}`;
};

export const openLink = (url: string) => {
  const host = useSessionStore.getState().host ?? "";
  const path = host && url.startsWith(`${host}/`) ? url.slice(host.length) : url;
  const route = inAppRoute(path, areaAccessNow());
  if (route) {
    router.push(route, { withAnchor: true });
    return;
  }
  // Any other relative link is a page of the web app, which only the browser can show.
  void Linking.openURL(path.startsWith("/") ? `${host}${path}` : url);
};

const TIME_LINK = "nexul-time:";

// The renderer draws the markdown natively, so each <t:…> goes in as a link carrying its code, which a tap reports back.
const withTimeLinks = (markdown: string, now: number): string =>
  splitDiscordTimes(markdown)
    .map((part) => {
      if (part.kind === "text") return part.text;
      const label = formatDiscordTime(part.time, now).replace(/[[\]\\]/g, "\\$&");
      return `[${label}](${TIME_LINK}${encodeURIComponent(part.time.code)})`;
    })
    .join("");

// Code, a link and an image keep an @ as it was typed.
const SHIELDED = /(`+[^`\n]+`+|!?\[[^\]\n]*\]\([^)\n]*\))/;
// A quoted block reaches the renderer as it is, so nothing in a text holding one is rewritten.
const QUOTED_BLOCK = /^(?: {0,3}~~~| {4}|\t)/m;

// The renderer colours links alone, so an @handle the server took as a mention goes in as one that leads nowhere.
const withMentionLinks = (markdown: string, handles: string[]): string => {
  if (handles.length === 0 || QUOTED_BLOCK.test(markdown)) return markdown;
  return markdown
    .split(SHIELDED)
    .map((piece, i) => {
      if (i % 2 === 1) return piece;
      return tokenizeMessageText(piece, handles)
        .map((part) => {
          if (part.kind === "link") return part.url;
          return part.kind === "mention" ? `[${part.text}](${MENTION_LINK})` : part.text;
        })
        .join("");
    })
    .join("");
};

const decoded = (s: string): string => {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
};

const timeAt = (url: string): OpenTime | null => {
  if (!url.startsWith(TIME_LINK)) return null;
  const part = splitDiscordTimes(decoded(url.slice(TIME_LINK.length)))[0];
  return part?.kind === "time" ? { time: part.time, at: null } : null;
};

// A tapped box: its index among this text's boxes and the line's plain text.
export type TaskPress = (index: number, text: string) => void;

interface MessageMarkdownProps {
  markdown: string;
  // Set where a tick saves; without it the boxes are inert, so a tap never shows a tick nothing kept.
  onTaskPress?: TaskPress | undefined;
  prose?: Prose;
  // The handles its writer mentioned, which read in the ember.
  mentions?: string[] | undefined;
}

const nobody: string[] = [];

// Anything markdown could read as more than words, an address the renderer would link, or a second paragraph.
const MARKED = /[\\`*_~#<>[\]|&^$]|https?:|www\.|\S@\S|\n|^\s*(?:[-+]|\d+[.)])\s|^ {4}/;

export const MessageMarkdown = ({ markdown, onTaskPress, prose = "message", mentions = nobody }: MessageMarkdownProps) => {
  const live = useMemo(() => hasRelativeTime(markdown), [markdown]);
  // Only a message with a relative time follows the clock, so the minute tick leaves every other one alone.
  const now = useClockStore((s) => (live ? s.now : 0));
  const timed = useMemo(() => withTimeLinks(withMentionLinks(markdown, mentions), now), [markdown, mentions, now]);
  const [open, setOpen] = useState<OpenTime | null>(null);
  const markdownStyle = useMarkdownStyle(prose);
  const onLinkPress = ({ url }: { url: string }) => {
    if (url.startsWith(MENTION_LINK)) return;
    const time = timeAt(url);
    if (time) return setOpen(time);
    openLink(url);
  };
  // Most of a thread is a plain sentence, and the platform's own text measures one far faster than a markdown view does.
  if (prose !== "reader" && !MARKED.test(timed)) {
    return (
      <Text selectable className={cn("leading-[23px]", prose === "message" && "text-soft-foreground")}>
        {timed}
      </Text>
    );
  }
  return (
    <>
      <EnrichedMarkdownText
        markdown={timed}
        flavor="github"
        markdownStyle={markdownStyle}
        onLinkPress={onLinkPress}
        enableTaskListItemToggle={!!onTaskPress}
        onTaskListItemPress={({ index, text }) => {
          if (!onTaskPress) return;
          haptics.toggle();
          onTaskPress(index, text);
        }}
      />
      <DiscordTimePopover open={open} onClose={() => setOpen(null)} />
    </>
  );
};
