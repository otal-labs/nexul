import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";

import type { Meeting } from "@nexul/client-core/calendar";
import type { MentionRef } from "@nexul/client-core/mention";

import { CallNotesConflictNotice } from "@/components/calendar/CallNotesConflictNotice";
import { CallNoteLinkMenu } from "@/components/calendar/CallNoteLinkMenu";
import { CallNoteLinks } from "@/components/calendar/CallNoteLinks";
import { FormTextarea } from "@/components/ticket/FormTextarea";
import { Button } from "@/components/ui/button";
import { errorMessage } from "@/api/client";
import { callNotesConflict, useSaveCallNotes } from "@/hooks/CalendarHooks";
import { useMoveToMeeting } from "@/hooks/useMeetingFormDialog";
import { CallNotesFormSchema, type CallNotesFormData } from "@/models/Meeting";

interface CallNotesFormProps {
  meeting: Meeting;
  slot: string;
  onDone: () => void;
}

const sameLink = (a: MentionRef) => (b: MentionRef) => a.type === b.type && a.id === b.id;

// Edits the notes in place; on an occurrence of a series the save lands on that occurrence, so the panel moves to it.
// The save names the notes it was written over, so one made after someone else's is refused and shows theirs instead.
export const CallNotesForm = ({ meeting, slot, onDone }: CallNotesFormProps) => {
  const save = useSaveCallNotes();
  const moveTo = useMoveToMeeting();
  const [base, setBase] = useState(meeting.call_notes_at);
  const [theirs, setTheirs] = useState<Meeting>();
  const { control, handleSubmit, watch, setValue, formState } = useForm<CallNotesFormData>({
    defaultValues: { call_notes: meeting.call_notes ?? "", call_note_links: meeting.call_note_links ?? [] },
    resolver: zodResolver(CallNotesFormSchema),
  });
  const links = watch("call_note_links");
  const setLinks = (next: MentionRef[]) => setValue("call_note_links", next, { shouldDirty: true });

  const submit = handleSubmit(async (data) => {
    try {
      const change = { ...data, ...(base && { call_notes_at: base }), ...(meeting.repeats !== "none" && { slot }) };
      const saved = await save.mutateAsync({ id: meeting.id, change });
      toast.success("Call notes saved");
      onDone();
      if (saved.id !== meeting.id) moveTo(saved, false);
    } catch (error) {
      const current = callNotesConflict(error);
      if (current) {
        setTheirs(current);
        setBase(current.call_notes_at);
        return;
      }
      toast.error(errorMessage(error));
    }
  });

  return (
    <form onSubmit={submit} className="space-y-3">
      {theirs && <CallNotesConflictNotice theirs={theirs} />}
      <FormTextarea
        control={control}
        name="call_notes"
        label="What the call decided"
        rows={6}
        placeholder="Decisions, action items, who does what"
        className="border-input bg-transparent"
      />
      {links.length > 0 && <CallNoteLinks links={links} onRemove={(link) => setLinks(links.filter((l) => !sameLink(link)(l)))} />}
      <div className="flex flex-wrap items-center gap-2">
        <CallNoteLinkMenu onPick={(link) => !links.some(sameLink(link)) && setLinks([...links, link])} />
        <span className="flex-1" />
        <Button type="button" variant="ghost" size="sm" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" size="sm" loading={formState.isSubmitting} disabled={!formState.isDirty}>
          Save notes
        </Button>
      </div>
    </form>
  );
};
