import { Segments, type Segment } from "@/components/Segments";
import type { DocView, useDocView } from "@/hooks/useDocView";

type DocViewSwitchProps = Pick<ReturnType<typeof useDocView>, "view" | "comments" | "openComments" | "questions" | "waiting" | "changes"> & { onChange: (view: DocView) => void };

// The doc's sides under its title; each count is what waits on someone, and the only marker on the doc.
export const DocViewSwitch = ({ view, comments, openComments, questions, waiting, changes, onChange }: DocViewSwitchProps) => {
  const segments: Segment<DocView>[] = [
    { value: "doc", label: "Doc" },
    ...(comments ? [{ value: "comments" as const, label: "Comments", count: openComments || undefined, spoken: openComments > 0 ? `Comments, ${openComments} open` : undefined }] : []),
    ...(questions ? [{ value: "questions" as const, label: "Questions", count: waiting || undefined, spoken: waiting > 0 ? `Questions, ${waiting} waiting` : undefined }] : []),
    ...(changes > 0 ? [{ value: "changes" as const, label: "Changes", count: changes, spoken: `Changes, ${changes} waiting` }] : []),
  ];
  return <Segments label="Doc sides" segments={segments} value={view} onChange={onChange} className="pb-3" />;
};
