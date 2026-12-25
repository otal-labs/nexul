import ArrowUp from "lucide-react-native/icons/arrow-up";
import CalendarClock from "lucide-react-native/icons/calendar-clock";
import Check from "lucide-react-native/icons/check";
import Monitor from "lucide-react-native/icons/monitor";
import { useRouter } from "expo-router";
import { useState } from "react";
import { Pressable, TextInput, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { findPlayTrigger } from "@nexul/client-core/mention";
import { textMax } from "@nexul/client-core/textLimits";

import { PlayMentionList } from "@/components/chat/PlayMentionList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Text } from "@/components/ui/text";
import { useEditMessage, usePostMessage } from "@/hooks/ChatHooks";
import { useAgentComputer } from "@/hooks/useAgentComputer";
import { cn } from "@/lib/utils";
import { computerName } from "@/models/Computer";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { useMessageEditStore, type EditingMessage } from "@/stores/messageEditStore";

interface ChatComposerProps {
  conversationId: string;
  // Mounted with key={editing?.messageId}: the edit seeds once, so entering or leaving an edit must remount.
  editing?: EditingMessage | null;
}

// One framed field holding the text and the send button; the frame turns to the ink focus ring, and Send is the ember once
// there is something to send. Holding Send queues the message behind the Agent's turn instead of steering into it.
export const ChatComposer = ({ conversationId, editing = null }: ChatComposerProps) => {
  const unsent = useChatDraftStore((s) => s.drafts[conversationId] ?? "");
  const keepUnsent = useChatDraftStore((s) => s.setDraft);
  const [edited, setEdited] = useState(editing?.body ?? "");
  const draft = editing ? edited : unsent;
  const setDraft = (text: string) => (editing ? setEdited(text) : keepUnsent(conversationId, text));
  const [focused, setFocused] = useState(false);
  // null while the caret sits at the end, the usual place after typing.
  const [caret, setCaret] = useState<number | null>(null);
  // Set once by a pick, which swaps the whole text: Android would otherwise leave the caret anywhere.
  const [pinned, setPinned] = useState<{ start: number; end: number } | undefined>(undefined);
  const router = useRouter();
  const post = usePostMessage(conversationId);
  const edit = useEditMessage();
  const stopEditing = useMessageEditStore((s) => s.stop);
  const { computers, computerId } = useAgentComputer(conversationId);
  const picked = computers.find((c) => c.id === computerId);
  const [brandForeground, muted, foreground] = useCSSVariable(["--color-brand-foreground", "--color-muted-foreground", "--color-foreground"]);
  const error = post.error ?? edit.error;
  const canSend = draft.trim() !== "" && draft.trim() !== editing?.body;
  const caretAt = Math.min(caret ?? draft.length, draft.length);
  const playTrigger = editing ? undefined : findPlayTrigger(draft.slice(0, caretAt));

  const changeDraft = (text: string) => {
    setDraft(text);
    setCaret(null);
  };

  const pickPlay = (label: string) => {
    if (!playTrigger) return;
    const rest = draft.slice(caretAt);
    const before = `${draft.slice(0, playTrigger.start)}${label} `;
    setDraft(`${before}${rest.startsWith(" ") ? rest.slice(1) : rest}`);
    setCaret(before.length);
    setPinned({ start: before.length, end: before.length });
  };

  // The draft clears at once because the optimistic row shows it; a failed send puts it back above what was typed since.
  const send = (queue = false) => {
    const body = draft.trim();
    if (body === "") return;
    if (editing) {
      edit.mutate({ messageId: editing.messageId, body }, { onSuccess: stopEditing });
      return;
    }
    changeDraft("");
    post.mutate({ body, queue, computerId });
  };

  return (
    <View className="gap-1 bg-background px-3 pb-2 pt-1.5">
      {editing && (
        <View className="flex-row items-center justify-between px-1">
          <Text className="text-row font-medium text-muted-foreground">Editing your message</Text>
          <Pressable role="button" aria-label="Cancel editing" onPress={stopEditing} hitSlop={8} className="min-h-8 justify-center px-1">
            <Text className="text-row font-medium">Cancel</Text>
          </Pressable>
        </View>
      )}
      {error && <ErrorDisplay error={error} className="px-1" />}
      {playTrigger && <PlayMentionList conversationId={conversationId} query={playTrigger.query} onPick={pickPlay} />}
      <View className={cn("flex-row items-end rounded-lg border bg-card py-1 pl-3.5 pr-1", focused ? "border-focus" : "border-input")}>
        <TextInput
          multiline
          maxLength={textMax}
          autoFocus={!!editing}
          value={draft}
          onChangeText={changeDraft}
          selection={pinned}
          onSelectionChange={(e) => {
            setCaret(e.nativeEvent.selection.end);
            setPinned(undefined);
          }}
          onFocus={() => setFocused(true)}
          onBlur={() => setFocused(false)}
          placeholder="Message"
          aria-label="Message"
          placeholderTextColorClassName="accent-muted-foreground"
          className="max-h-32 min-h-10 flex-1 py-2.5 font-sans text-base leading-5 text-foreground"
        />
        {!editing && computers.length > 1 && (
          <Pressable
            role="button"
            aria-label={picked ? `@Agent runs on ${computerName(picked)}` : "@Agent runs on your run order"}
            onPress={() => router.push({ pathname: "/chat/agent-computer", params: { conversationId } })}
            className="h-10 min-w-10 max-w-28 flex-row items-center justify-center gap-1.5 rounded-md px-2 active:bg-accent"
          >
            <Monitor color={String(picked ? foreground : muted)} size={20} />
            {picked && (
              <Text numberOfLines={1} className="shrink font-mono text-xs">
                {computerName(picked)}
              </Text>
            )}
          </Pressable>
        )}
        {!editing && (
          <Pressable
            role="button"
            aria-label="Schedule message"
            onPress={() => router.push({ pathname: "/chat/schedule", params: { conversationId, body: draft.trim() } })}
            className="size-10 items-center justify-center rounded-md active:bg-accent"
          >
            <CalendarClock color={String(muted)} size={20} />
          </Pressable>
        )}
        <Pressable
          role="button"
          aria-label={editing ? "Save" : "Send"}
          disabled={!canSend}
          onPress={() => send()}
          {...(!editing && {
            onLongPress: () => send(true),
            accessibilityHint: "Hold to queue it behind the Agent's turn",
            accessibilityActions: [{ name: "longpress", label: "Queue behind the Agent" }],
            onAccessibilityAction: () => send(true),
          })}
          className={cn("size-10 items-center justify-center rounded-md", canSend && "bg-brand active:bg-brand/85")}
        >
          {editing && <Check color={String(canSend ? brandForeground : muted)} size={20} />}
          {!editing && <ArrowUp color={String(canSend ? brandForeground : muted)} size={20} />}
        </Pressable>
      </View>
    </View>
  );
};
