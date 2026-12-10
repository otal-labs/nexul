import type { Meeting } from "@nexul/client-core/calendar";

import { CallNoteLinks } from "@/components/calendar/CallNoteLinks";
import { ClampedMarkdown } from "@/components/calendar/ClampedMarkdown";
import { InlineNotice } from "@/components/InlineNotice";

// Someone saved while this person was writing: their notes beside the draft, which stays in the box until saved again.
export const CallNotesConflictNotice = ({ theirs }: { theirs: Meeting }) => {
  const notes = theirs.call_notes ?? "";
  const links = theirs.call_note_links ?? [];
  return (
    <InlineNotice tone="warning" title="Someone saved these notes while you were writing">
      <p>Yours are still in the box. Merge in what you need from theirs, then save again.</p>
      <div className="mt-2 space-y-2 text-foreground">
        {notes !== "" && <ClampedMarkdown text={notes} />}
        {notes === "" && <p className="text-muted-foreground">They cleared the notes.</p>}
        {links.length > 0 && <CallNoteLinks links={links} />}
      </div>
    </InlineNotice>
  );
};
