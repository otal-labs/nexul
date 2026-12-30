import { useMemo } from "react";
import { Image, View } from "react-native";
import { useUniwind } from "uniwind";

import { mentionChipText } from "@nexul/client-core/mention";

import { MessageBody } from "@/components/chat/MessageBody";
import type { TaskPress } from "@/components/chat/MessageMarkdown";
import { HeldHtmlPage } from "@/components/docs/HeldHtmlPage";
import { HtmlPageView } from "@/components/docs/HtmlPageView";
import { useResolveMentions } from "@/hooks/MentionHooks";
import { useMentionName } from "@/hooks/PeopleHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { escapeText, linkMention, LOCK_MARK, mentionRefs, readerMarkdown, splitHtmlPages, type MentionWriter } from "@/models/Doc";
import { taskStarts } from "@/models/TaskList";

// The markdown renderer takes only images inline, so the lock is a bundled glyph per theme (web/scripts/generateIcons.ts).
const lockImage = {
  dark: Image.resolveAssetSource(require("../../../assets/lock-dark.png")).uri,
  light: Image.resolveAssetSource(require("../../../assets/lock-light.png")).uri,
};

interface DocBodyProps {
  body: string;
  // Set where the body may be text no member wrote: its pages then wait for the reader's tap, named as this.
  pageAuthor?: string | undefined;
  // Holds images from other sites until the reader follows them, where no member wrote the body.
  holdOutsideImages?: boolean | undefined;
  // Set where a tick saves: each box's index across the whole body, in the order the body holds them.
  onTaskPress?: TaskPress | undefined;
}

// Doc and ticket bodies are canonical Tiptap JSON (ADR 0026); richBodyToMarkdown converts them so the reader renders
// through the same markdown component Chat uses, rather than a second hand-rolled one, with people named live.
export const DocBody = ({ body, pageAuthor, holdOutsideImages = false, onTaskPress }: DocBodyProps) => {
  const workspace = useSelectedWorkspace();
  const nameFor = useMentionName(workspace?.id);
  const refs = useMemo(() => mentionRefs(body), [body]);
  const { data: chips } = useResolveMentions(workspace?.id, refs);
  const parts = useMemo(() => splitHtmlPages(body), [body]);
  const lock = useUniwind().theme === "dark" ? lockImage.dark : lockImage.light;

  // A mention the viewer can't open keeps its text, locked and inert, as the web's pill does (ADR 0148).
  const write: MentionWriter = (type, id, label) => {
    const chip = chips?.find((c) => c.type === type && c.id === id);
    const text = mentionChipText(type, workspace?.mention_chip_template ?? "", chip, label, id);
    if (chip?.can_open) return linkMention(type, id, text);
    return `${escapeText(text)} ${LOCK_MARK}`;
  };

  const markdowns = parts.map((part) => (part.kind === "body" ? readerMarkdown(part.body, holdOutsideImages, lock, nameFor, write) : ""));
  const starts = taskStarts(markdowns);
  // A text that opens on a heading brings the heading's own space with it, which the place it stands in already gives.
  const headed = /^\s*#{1,2} /.test(markdowns[0] ?? "");
  return parts.map((part, i) => (
    <View key={i} className={headed && i === 0 ? "-mt-4" : ""}>
      {part.kind === "page" && pageAuthor === undefined && <HtmlPageView code={part.code} />}
      {part.kind === "page" && pageAuthor !== undefined && <HeldHtmlPage code={part.code} author={pageAuthor} />}
      {part.kind === "body" && (
        <MessageBody loadOutsideImages prose="reader" body={markdowns[i] ?? ""} onTaskPress={onTaskPress && ((index, text) => onTaskPress((starts[i] ?? 0) + index, text))} />
      )}
    </View>
  ));
};
