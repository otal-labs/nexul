import { useRouter } from "expo-router";
import { useRef, useState } from "react";
import { Pressable, TextInput, View } from "react-native";
import Animated, { useAnimatedStyle, useDerivedValue, withSpring, withTiming } from "react-native-reanimated";
import { useCSSVariable } from "uniwind";

import { findPlayTrigger } from "@nexul/client-core/mention";
import { textMax } from "@nexul/client-core/textLimits";

import { PlayMentionList } from "@/components/chat/PlayMentionList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FLOAT } from "@/components/ui/capsule";
import { ArrowUp, AtSign, CalendarClock, Check, Monitor, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useEditMessage, usePostMessage } from "@/hooks/ChatHooks";
import { useAgentComputer } from "@/hooks/useAgentComputer";
import { ease, settle, useReducedMotion } from "@/lib/motion";
import { cn } from "@/lib/utils";
import { computerName } from "@/models/Computer";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { useMessageEditStore, type EditingMessage } from "@/stores/messageEditStore";

interface ChatComposerProps {
  conversationId: string;
  // The conversation's name, which the empty field shows.
  name?: string;
  // Mounted with key={editing?.messageId}: the edit seeds once, so entering or leaving an edit must remount.
  editing?: EditingMessage | null;
}

const Tool = ({ icon, label, onPress, value }: { icon: Glyph; label: string; onPress: () => void; value?: string | undefined }) => (
  <Pressable role="button" aria-label={label} onPress={onPress} className="h-11 min-w-11 shrink flex-row items-center justify-center gap-1.5 rounded-full px-2.5 active:bg-accent">
    <Icon as={icon} className="size-[21px] text-soft-foreground" />
    {!!value && (
      <Text numberOfLines={1} className="max-w-32 shrink text-row">
        {value}
      </Text>
    )}
  </Pressable>
);

interface SendButtonProps {
  saving: boolean;
  ready: boolean;
  onSend: () => void;
  onQueue: () => void;
}

// Comes in once there is something to send. Holding it queues the message behind the Agent's turn instead of steering into it.
const SendButton = ({ saving, ready, onSend, onQueue }: SendButtonProps) => {
  const reduced = useReducedMotion();
  const [ink, faint] = useCSSVariable(["--color-brand-foreground", "--color-faint"]);
  const shown = useDerivedValue(() => (reduced ? withTiming(ready ? 1 : 0, { duration: 150, easing: ease.standard }) : withSpring(ready ? 1 : 0, settle)), [ready, reduced]);
  const style = useAnimatedStyle(() => ({ opacity: shown.get(), transform: [{ scale: reduced ? 1 : 0.6 + 0.4 * shown.get() }] }));
  const Mark = saving ? Check : ArrowUp;
  return (
    <Pressable
      role="button"
      aria-label={saving ? "Save" : "Send"}
      disabled={!ready}
      onPress={onSend}
      {...(!saving && {
        onLongPress: onQueue,
        accessibilityHint: "Hold to queue it behind the Agent's turn",
        accessibilityActions: [{ name: "longpress", label: "Queue behind the Agent" }],
        onAccessibilityAction: onQueue,
      })}
      className="size-11 items-center justify-center active:opacity-80"
    >
      <View className="size-9 items-center justify-center rounded-full bg-secondary">
        <Mark color={String(faint)} size={20} />
        <Animated.View style={style} className="absolute size-9 items-center justify-center rounded-full bg-brand">
          <Mark color={String(ink)} size={20} />
        </Animated.View>
      </View>
    </Pressable>
  );
};

// One floating panel: the text on top, what goes with it in a row below.
export const ChatComposer = ({ conversationId, name = "", editing = null }: ChatComposerProps) => {
  const unsent = useChatDraftStore((s) => s.drafts[conversationId] ?? "");
  const keepUnsent = useChatDraftStore((s) => s.setDraft);
  const [edited, setEdited] = useState(editing?.body ?? "");
  const draft = editing ? edited : unsent;
  const setDraft = (text: string) => (editing ? setEdited(text) : keepUnsent(conversationId, text));
  const field = useRef<TextInput>(null);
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
  const error = post.error ?? edit.error;
  const canSend = draft.trim() !== "" && draft.trim() !== editing?.body;
  const caretAt = Math.min(caret ?? draft.length, draft.length);
  const playTrigger = editing ? undefined : findPlayTrigger(draft.slice(0, caretAt));

  const changeDraft = (text: string) => {
    setDraft(text);
    setCaret(null);
  };

  // Puts text in place of what runs from start to the caret, and leaves the caret right after it.
  const insert = (start: number, text: string) => {
    const rest = draft.slice(caretAt);
    const before = `${draft.slice(0, start)}${text} `;
    setDraft(`${before}${rest.startsWith(" ") ? rest.slice(1) : rest}`);
    setCaret(before.length);
    setPinned({ start: before.length, end: before.length });
  };

  const askAgent = () => {
    const glued = caretAt > 0 && !/\s/.test(draft.charAt(caretAt - 1));
    insert(caretAt, glued ? " @Agent" : "@Agent");
    field.current?.focus();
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
    <View className={cn("rounded-2xl px-1.5 pb-1.5 pt-1", FLOAT)}>
      {editing && (
        <View className="flex-row items-center justify-between pl-3 pr-1">
          <Text className="text-row font-medium text-muted-foreground">Editing your message</Text>
          <Pressable role="button" aria-label="Cancel editing" onPress={stopEditing} className="min-h-11 justify-center rounded-full px-3 active:bg-accent">
            <Text className="text-label font-medium">Cancel</Text>
          </Pressable>
        </View>
      )}
      {error && <ErrorDisplay error={error} className="px-3" />}
      {playTrigger && <PlayMentionList conversationId={conversationId} query={playTrigger.query} onPick={(label) => insert(playTrigger.start, label)} />}
      <TextInput
        ref={field}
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
        placeholder={name && name.length <= 24 ? `Message ${name}` : "Message"}
        aria-label="Message"
        placeholderTextColorClassName="accent-muted-foreground"
      cursorColorClassName="accent-brand"
      selectionColorClassName="accent-brand/40"
        className="max-h-36 min-h-11 px-3 pb-1 pt-2.5 font-sans text-body text-foreground"
      />
      <View className="flex-row items-center justify-between">
        <View className="shrink flex-row items-center">
          {!editing && <Tool icon={AtSign} label="Ask the Agent" onPress={askAgent} />}
          {!editing && (
            <Tool icon={CalendarClock} label="Schedule message" onPress={() => router.push({ pathname: "/chat/schedule", params: { conversationId, body: draft.trim() } })} />
          )}
          {!editing && computers.length > 1 && (
            <Tool
              icon={Monitor}
              label={picked ? `@Agent runs on ${computerName(picked)}` : "@Agent runs on your run order"}
              value={picked && computerName(picked)}
              onPress={() => router.push({ pathname: "/chat/agent-computer", params: { conversationId } })}
            />
          )}
        </View>
        <SendButton saving={!!editing} ready={canSend} onSend={() => send()} onQueue={() => send(true)} />
      </View>
    </View>
  );
};
