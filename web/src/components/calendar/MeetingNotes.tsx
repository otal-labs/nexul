import { ClampedMarkdown } from "@/components/calendar/ClampedMarkdown";
import { Microheader } from "@/components/Microheader";

// A meeting's notes under the people, held to eight lines until opened, so who's coming stays in view.
export const MeetingNotes = ({ notes }: { notes: string }) => (
  <section aria-label="Notes">
    <Microheader>Notes</Microheader>
    <ClampedMarkdown text={notes} />
  </section>
);
