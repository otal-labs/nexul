import { useRouter } from "expo-router";
import FileText from "lucide-react-native/icons/file-text";
import Lock from "lucide-react-native/icons/lock";
import NotebookPen from "lucide-react-native/icons/notebook-pen";
import SquareKanban from "lucide-react-native/icons/square-kanban";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { callNotesWording, takesCallNotes, type Meeting } from "@nexul/client-core/calendar";
import { mentionChipText, type MentionRef } from "@nexul/client-core/mention";

import { MessageBody } from "@/components/chat/MessageBody";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { callNotesConflict, useSaveCallNotes } from "@/hooks/CalendarHooks";
import { useResolveMentions } from "@/hooks/MentionHooks";
import { useAreaAccess, useSelectedWorkspace } from "@/hooks/WorkspaceHooks";

// The tickets and docs the notes link, each opening where the viewer may read it; linking them stays on the web.
const CallNoteLinks = ({ links }: { links: MentionRef[] }) => {
  const router = useRouter();
  const workspace = useSelectedWorkspace();
  const canReadTickets = useAreaAccess()?.("tickets") ?? false;
  const { data: chips } = useResolveMentions(workspace?.id, links);
  return (
    <View aria-label="Linked tickets and docs">
      {links.map((link) => {
        const chip = chips?.find((c) => c.type === link.type && c.id === link.id);
        const text = mentionChipText(link.type, workspace?.mention_chip_template ?? "", chip, link.id, link.id);
        const opens = !!chip?.can_open && (link.type === "doc" || canReadTickets);
        const locked = !!chips && !chip?.can_open;
        const mark = locked ? Lock : link.type === "ticket" ? SquareKanban : FileText;
        return (
          <Pressable
            key={`${link.type}:${link.id}`}
            role={opens ? "link" : undefined}
            disabled={!opens}
            onPress={() => router.push(link.type === "ticket" ? `/board/ticket/${link.id}` : `/more/docs/${link.id}`)}
            className="min-h-11 flex-row items-center gap-2 rounded-md active:bg-accent"
          >
            <Icon as={mark} size={16} className="text-muted-foreground" />
            <Text className={opens ? "shrink text-row" : "shrink text-row text-muted-foreground"}>{text}</Text>
          </Pressable>
        );
      })}
    </View>
  );
};

// Someone saved while this person was writing: their notes above the draft, which stays in the box until saved again.
const ConflictNotice = ({ theirs }: { theirs: Meeting }) => (
  <View role="alert" className="gap-2 rounded-xl border border-border bg-surface-2 p-4">
    <View className="flex-row items-start gap-2.5">
      <View className="mt-1.5 size-2.5 rounded-full bg-warning-mark" />
      <Text className="flex-1 font-semibold">{callNotesWording.conflictTitle}</Text>
    </View>
    <Text className="text-sm text-muted-foreground">{callNotesWording.conflictBody}</Text>
    {theirs.call_notes ? <MessageBody body={theirs.call_notes} /> : <Text className="text-sm text-muted-foreground">{callNotesWording.cleared}</Text>}
  </View>
);

interface CallNotesEditorProps {
  meeting: Meeting;
  slot: string;
  onDone: () => void;
}

// The save names the notes it was written over, so one made after someone else's is refused and shows theirs instead;
// on an occurrence of a series the notes land on that occurrence, so the screen moves to it.
const CallNotesEditor = ({ meeting, slot, onDone }: CallNotesEditorProps) => {
  const router = useRouter();
  const save = useSaveCallNotes();
  const [draft, setDraft] = useState(meeting.call_notes ?? "");
  const [base, setBase] = useState(meeting.call_notes_at);
  const [theirs, setTheirs] = useState<Meeting>();
  const conflict = !!save.error && !!callNotesConflict(save.error);

  const submit = () =>
    save.mutate(
      { id: meeting.id, change: { call_notes: draft, ...(base && { call_notes_at: base }), ...(meeting.repeats !== "none" && { slot }) } },
      {
        onSuccess: (saved) => {
          onDone();
          if (saved.id !== meeting.id) router.replace({ pathname: "/more/calendar/[id]", params: { id: saved.id } });
        },
        onError: (error) => {
          const current = callNotesConflict(error);
          if (!current) return;
          setTheirs(current);
          setBase(current.call_notes_at);
        },
      },
    );

  return (
    <View className="gap-3">
      {theirs && <ConflictNotice theirs={theirs} />}
      <Textarea aria-label="What the call decided" placeholder="Decisions, action items, who does what" value={draft} onChangeText={setDraft} />
      {save.error && !conflict && <ErrorDisplay error={save.error} className="px-0" />}
      <View className="flex-row flex-wrap justify-end gap-2">
        <Button variant="ghost" onPress={onDone}>
          <Text>Cancel</Text>
        </Button>
        <Button aria-busy={save.isPending} disabled={!theirs && draft === (meeting.call_notes ?? "")} onPress={submit}>
          <Text>Save notes</Text>
        </Button>
      </View>
    </View>
  );
};

interface CallNotesSectionProps {
  meeting: Meeting;
  // The occurrence the screen shows; a repeating meeting takes notes on one that has started.
  slot: string;
}

// What the call decided, readable and writable by everyone the meeting is for; the server shows a meeting to no one else.
export const CallNotesSection = ({ meeting, slot }: CallNotesSectionProps) => {
  const [editing, setEditing] = useState(false);
  const [openedAt] = useState(() => Date.now());
  if (!takesCallNotes(meeting, slot, openedAt)) return null;
  const notes = meeting.call_notes ?? "";
  const links = meeting.call_note_links ?? [];
  const empty = notes === "" && links.length === 0;
  return (
    <View aria-label="Call notes" className="gap-2">
      <View className="min-h-11 flex-row items-center justify-between gap-2">
        <Microheader>Call notes</Microheader>
        {!editing && (
          <Button variant="ghost" size="sm" onPress={() => setEditing(true)}>
            <Icon as={NotebookPen} size={16} className="text-muted-foreground" />
            <Text>{empty ? "Write notes" : "Edit notes"}</Text>
          </Button>
        )}
      </View>
      {editing && <CallNotesEditor meeting={meeting} slot={slot} onDone={() => setEditing(false)} />}
      {!editing && empty && <Text className="text-sm text-muted-foreground">{callNotesWording.empty}</Text>}
      {!editing && notes !== "" && <MessageBody body={notes} />}
      {links.length > 0 && <CallNoteLinks links={links} />}
    </View>
  );
};
