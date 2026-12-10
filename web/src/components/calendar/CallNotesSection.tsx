import { NotebookPenIcon } from "lucide-react";
import { useState } from "react";

import { takesCallNotes, type Meeting } from "@nexul/client-core/calendar";

import { CallNoteLinks } from "@/components/calendar/CallNoteLinks";
import { ClampedMarkdown } from "@/components/calendar/ClampedMarkdown";
import { CallNotesForm } from "@/components/calendar/CallNotesForm";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { useNow } from "@/hooks/useNow";

interface CallNotesSectionProps {
  meeting: Meeting;
  slot: string;
}

// What the call decided, readable and writable by everyone the meeting is for; nothing here is recorded from the call.
export const CallNotesSection = ({ meeting, slot }: CallNotesSectionProps) => {
  const [editing, setEditing] = useState(false);
  const now = useNow(false);
  if (!takesCallNotes(meeting, slot, now)) return null;
  const notes = meeting.call_notes ?? "";
  const links = meeting.call_note_links ?? [];
  const empty = notes === "" && links.length === 0;
  return (
    <section aria-label="Call notes" className="space-y-2">
      <div className="flex min-h-8 items-center justify-between gap-2">
        <Microheader>Call notes</Microheader>
        {!editing && (
          <Button variant="ghost" size="sm" className="text-muted-foreground" onClick={() => setEditing(true)}>
            <NotebookPenIcon aria-hidden />
            {empty ? "Write notes" : "Edit notes"}
          </Button>
        )}
      </div>
      {editing && <CallNotesForm meeting={meeting} slot={slot} onDone={() => setEditing(false)} />}
      {!editing && empty && <p className="text-sm text-muted-foreground">Nothing written yet. Notes here are for the people invited.</p>}
      {!editing && notes !== "" && <ClampedMarkdown text={notes} />}
      {!editing && links.length > 0 && <CallNoteLinks links={links} />}
    </section>
  );
};
