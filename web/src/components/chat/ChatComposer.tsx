import {
  useRef,
  useState,
  type ChangeEvent,
  type ClipboardEvent,
  type DragEvent,
  type KeyboardEvent,
  type MouseEvent,
} from "react";

import { handBack } from "@nexul/client-core/chat";
import { findPlayTrigger } from "@nexul/client-core/mention";

import { Textarea } from "@/components/ui/textarea";
import { ComposerAttachButton } from "@/components/chat/ComposerAttachButton";
import { ComposerAttachmentStrip } from "@/components/chat/ComposerAttachmentStrip";
import { ComposerComputerButton } from "@/components/chat/ComposerComputerButton";
import { ComposerEmojiButton } from "@/components/chat/ComposerEmojiButton";
import { ComposerMentionSuggestions } from "@/components/chat/ComposerMentionSuggestions";
import { ComposerScheduleButton } from "@/components/chat/ComposerScheduleButton";
import { ComposerSteerHint } from "@/components/chat/ComposerSteerHint";
import { useComposerAttachments } from "@/hooks/ComposerAttachmentHooks";
import { useFetchWorkspacePeople } from "@/hooks/PeopleHooks";
import { useFetchAssignablePlays } from "@/hooks/PlayHooks";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import {
  buildMentionCandidates,
  composeMessageBody,
  findMentionTrigger,
  matchesMentionPrefix,
  type MentionCandidate,
  type MentionTriggerState,
} from "@/models/Chat";
import { isComposing } from "@/lib/composing";

const MAX_MENTION_MATCHES = 8;

interface ChatComposerProps {
  workspaceId: string;
  conversationId: string;
  placeholder?: string;
  // ticketProjectId: set in a ticket's thread, where "@Agent <play>" starts that play on the ticket.
  ticketProjectId?: string;
  // dockRef receives the slot above the field that an open question renders into.
  dockRef?: (element: HTMLDivElement | null) => void;
  // queue: the Agent's turn this starts waits behind the one under way instead of steering into it.
  onSend: (body: string, queue: boolean) => Promise<void>;
}

// ponytail: mention picker anchors to the composer, not the caret; upgrade to text-mirror measurement if felt.
export const ChatComposer = ({ workspaceId, conversationId, placeholder = "Message…", ticketProjectId = "", dockRef, onSend }: ChatComposerProps) => {
  const value = useChatDraftStore((s) => s.drafts[conversationId] ?? "");
  const setDraft = useChatDraftStore((s) => s.setDraft);
  const setValue = (text: string) => setDraft(conversationId, text);
  const [trigger, setTrigger] = useState<(MentionTriggerState & { play?: boolean }) | undefined>(undefined);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [sending, setSending] = useState(false);
  const textareaRef = useRef<HTMLTextAreaElement>(null);

  const { data: people } = useFetchWorkspacePeople(workspaceId);
  const { pending, isUploading, addFiles, remove, reset } = useComposerAttachments(conversationId);
  const { data: plays } = useFetchAssignablePlays(workspaceId, ticketProjectId);
  const candidates: MentionCandidate[] = trigger?.play
    ? (plays ?? []).map((p) => ({ kind: "play", handle: p.label, label: p.label }))
    : buildMentionCandidates(people ?? []);
  const matches = trigger
    ? candidates.filter((c) => matchesMentionPrefix(c, trigger.query)).slice(0, MAX_MENTION_MATCHES)
    : [];

  const syncTrigger = (text: string, caret: number) => {
    const before = text.slice(0, caret);
    const play = ticketProjectId ? findPlayTrigger(before) : undefined;
    setTrigger(findMentionTrigger(before) ?? (play && { ...play, play: true }));
    setSelectedIndex(0);
  };

  const handleChange = (event: ChangeEvent<HTMLTextAreaElement>) => {
    setValue(event.target.value);
    syncTrigger(event.target.value, event.target.selectionStart ?? event.target.value.length);
  };

  const handleClickOrKeyUp = (event: MouseEvent<HTMLTextAreaElement>) => {
    syncTrigger(value, event.currentTarget.selectionStart ?? value.length);
  };

  const pickMention = (candidate: MentionCandidate) => {
    if (!trigger) return;
    const caret = textareaRef.current?.selectionStart ?? value.length;
    const before = value.slice(0, trigger.start);
    const after = value.slice(caret);
    const inserted = candidate.kind === "play" ? `${candidate.handle} ` : `@${candidate.handle} `;
    setValue(`${before}${inserted}${after}`);
    setTrigger(undefined);
    const cursor = before.length + inserted.length;
    requestAnimationFrame(() => textareaRef.current?.setSelectionRange(cursor, cursor));
  };

  // The textarea keeps its selection while the picker has focus, so the emoji lands where the caret was.
  const insertEmoji = (emoji: string) => {
    const el = textareaRef.current;
    const start = el?.selectionStart ?? value.length;
    const end = el?.selectionEnd ?? value.length;
    setValue(value.slice(0, start) + emoji + value.slice(end));
    const cursor = start + emoji.length;
    requestAnimationFrame(() => {
      el?.focus();
      el?.setSelectionRange(cursor, cursor);
    });
  };

  const clear = () => {
    setValue("");
    setTrigger(undefined);
    reset();
  };

  const send = async (queue: boolean) => {
    const body = value.trim();
    if ((body === "" && pending.length === 0) || sending || isUploading) return;
    // Clears on Enter like a chat app, not after the round-trip; a failed post hands the text back, above what was typed since.
    const composed = composeMessageBody(body, pending.map((p) => p.attachment));
    setSending(true);
    clear();
    try {
      await onSend(composed, queue);
    } catch {
      setValue(handBack(composed, useChatDraftStore.getState().drafts[conversationId] ?? ""));
    } finally {
      setSending(false);
    }
  };

  const handlePaste = (event: ClipboardEvent<HTMLTextAreaElement>) => {
    const files = Array.from(event.clipboardData?.files ?? []);
    if (files.length === 0) return;
    event.preventDefault();
    addFiles(files);
  };

  const handleDrop = (event: DragEvent<HTMLDivElement>) => {
    const files = Array.from(event.dataTransfer?.files ?? []);
    if (files.length === 0) return;
    event.preventDefault();
    addFiles(files);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (isComposing(event)) return;
    if (matches.length > 0) {
      if (event.key === "ArrowDown") {
        event.preventDefault();
        setSelectedIndex((i) => (i + 1) % matches.length);
        return;
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        setSelectedIndex((i) => (i - 1 + matches.length) % matches.length);
        return;
      }
      if (event.key === "Enter" || event.key === "Tab") {
        event.preventDefault();
        const picked = matches[selectedIndex];
        if (picked) pickMention(picked);
        return;
      }
      if (event.key === "Escape") {
        setTrigger(undefined);
        return;
      }
    }
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      void send(event.metaKey || event.ctrlKey);
    }
  };

  return (
    <div className="pt-1 pb-3" onDragOver={(e) => e.preventDefault()} onDrop={handleDrop}>
      <div className="relative mx-auto w-full max-w-[var(--chat-column,48rem)] px-3">
        {trigger && matches.length > 0 && (
          <ComposerMentionSuggestions matches={matches} selectedIndex={selectedIndex} onPick={pickMention} />
        )}
        {pending.length > 0 && <ComposerAttachmentStrip pending={pending} onRemove={remove} />}
        <div ref={dockRef} className="peer empty:hidden" />
        {/* One framed field holding attach, text and emoji; the frame takes the focus ring, not the textarea. */}
        <div className="flex items-start gap-1 rounded-lg peer-[:not(:empty)]:rounded-t-none bg-card p-1 shadow-card ring-1 ring-input transition-shadow duration-150 ease-standard focus-within:ring-ring/60">
          <ComposerAttachButton onFiles={addFiles} />
          {/* The placeholder is drawn over the field, since a textarea's own cannot end in an ellipsis. */}
          <div className="relative min-w-0 flex-1">
            <Textarea
              ref={textareaRef}
              aria-label="Message"
              placeholder={placeholder}
              value={value}
              onChange={handleChange}
              onKeyDown={handleKeyDown}
              onClick={handleClickOrKeyUp}
              onPaste={handlePaste}
              rows={1}
              className="quiet-focus field-sizing-content max-h-[50dvh] min-h-9 placeholder:truncate placeholder:text-transparent resize-none border-0 bg-transparent px-1.5 py-2 text-sm shadow-none dark:bg-transparent"
            />
            {!value && (
              <span aria-hidden className="pointer-events-none absolute inset-x-0 top-0 truncate px-1.5 py-2 text-sm text-muted-foreground">
                {placeholder}
              </span>
            )}
          </div>
          <ComposerComputerButton conversationId={conversationId} />
          <ComposerEmojiButton onPick={insertEmoji} />
          <ComposerScheduleButton conversationId={conversationId} body={composeMessageBody(value.trim(), pending.map((p) => p.attachment))} onScheduled={clear} />
        </div>
        <ComposerSteerHint conversationId={conversationId} />
      </div>
    </div>
  );
};
