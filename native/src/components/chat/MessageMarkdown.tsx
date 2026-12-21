import { router, type Href } from "expo-router";
import { useMemo, useState } from "react";
import { Linking } from "react-native";
import { EnrichedMarkdownText, type MarkdownStyle } from "react-native-enriched-markdown";
import { useCSSVariable } from "uniwind";

import { formatDiscordTime, hasRelativeTime, splitDiscordTimes } from "@nexul/client-core/discordTime";
import type { Area } from "@nexul/client-core/permissions";

import { DiscordTimePopover, type OpenTime } from "@/components/chat/DiscordTimePopover";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { haptics } from "@/lib/haptics";
import { useClockStore } from "@/stores/clockStore";
import { useSessionStore } from "@/stores/sessionStore";

// The viewer's areas, undefined until their role loads.
type AreaCheck = ((area: Area) => boolean) | undefined;

const sans = "Inter";
const mono = "JetBrains Mono";

// The native renderer cannot read the stylesheet, so it takes the same tokens as values.
const useMarkdownStyle = (): MarkdownStyle => {
  const [fg, muted, line, fill, ember, onEmber, field] = useCSSVariable([
    "--color-foreground",
    "--color-muted-foreground",
    "--color-border",
    "--color-surface-2",
    "--color-brand",
    "--color-brand-foreground",
    "--color-input",
  ]);
  const [foreground, mutedForeground, border, surface] = [String(fg), String(muted), String(line), String(fill)];
  const [brand, brandForeground, input] = [String(ember), String(onEmber), String(field)];
  return useMemo(() => {
    const body = { fontFamily: sans, fontSize: 15, lineHeight: 21, color: foreground };
    const heading = { fontFamily: sans, fontWeight: "600", color: foreground };
    return {
      paragraph: body,
      h1: { ...heading, fontSize: 20 },
      h2: { ...heading, fontSize: 18 },
      h3: { ...heading, fontSize: 16 },
      strong: { color: foreground },
      em: { color: foreground },
      link: { color: foreground, underline: true },
      list: { ...body, bulletColor: mutedForeground, markerColor: mutedForeground },
      blockquote: { ...body, color: mutedForeground, borderColor: border, backgroundColor: "transparent" },
      code: { fontFamily: mono, color: foreground, backgroundColor: surface, borderColor: border },
      thematicBreak: { color: border, height: 1 },
      // The web's box: an outline, filled with the ember once ticked; the line keeps its own colour.
      taskList: { borderColor: input, checkedColor: brand, checkmarkColor: brandForeground, checkedTextColor: foreground, checkedStrikethrough: false },
      inlineImage: { size: 15 },
      codeBlock: {
        fontFamily: mono,
        fontSize: 13,
        color: foreground,
        backgroundColor: surface,
        borderColor: border,
        borderWidth: 1,
        borderRadius: 6,
        padding: 10,
      },
    };
  }, [foreground, mutedForeground, border, surface, brand, brandForeground, input]);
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

export const openLink = (url: string, canRead: AreaCheck) => {
  const host = useSessionStore.getState().host ?? "";
  const path = host && url.startsWith(`${host}/`) ? url.slice(host.length) : url;
  const route = inAppRoute(path, canRead);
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
}

export const MessageMarkdown = ({ markdown, onTaskPress }: MessageMarkdownProps) => {
  const canRead = useAreaAccess();
  const live = useMemo(() => hasRelativeTime(markdown), [markdown]);
  // Only a message with a relative time follows the clock, so the minute tick leaves every other one alone.
  const now = useClockStore((s) => (live ? s.now : 0));
  const timed = useMemo(() => withTimeLinks(markdown, now), [markdown, now]);
  const [open, setOpen] = useState<OpenTime | null>(null);
  const onLinkPress = ({ url }: { url: string }) => {
    const time = timeAt(url);
    if (time) return setOpen(time);
    openLink(url, canRead);
  };
  return (
    <>
      <EnrichedMarkdownText
        markdown={timed}
        flavor="github"
        markdownStyle={useMarkdownStyle()}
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
