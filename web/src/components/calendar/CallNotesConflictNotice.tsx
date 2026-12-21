import { callNotesWording, type Meeting } from "@nexul/client-core/calendar";

import { CallNoteLinks } from "@/components/calendar/CallNoteLinks";
import { ClampedMarkdown } from "@/components/calendar/ClampedMarkdown";
import { InlineNotice } from "@/components/InlineNotice";

// Someone saved while this person was writing: their notes beside the draft, which stays in the box until saved again.
export const CallNotesConflictNotice = ({ theirs }: { theirs: Meeting }) => {
  const notes = theirs.call_notes ?? "";
  const links = theirs.call_note_links ?? [];
  return (
    <InlineNotice tone="warning" title={callNotesWording.conflictTitle}>
      <p>{callNotesWording.conflictBody}</p>
      <div className="mt-2 space-y-2 text-foreground">
        {notes !== "" && <ClampedMarkdown text={notes} />}
        {notes === "" && <p className="text-muted-foreground">{callNotesWording.cleared}</p>}
        {links.length > 0 && <CallNoteLinks links={links} />}
      </div>
    </InlineNotice>
  );
};
