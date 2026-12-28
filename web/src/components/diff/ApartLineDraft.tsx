import { LinePlace } from "@/components/diff/LinePlace";
import { Button } from "@/components/ui/button";
import { dropLineDraft, useLineDraft } from "@/hooks/LineDraftHooks";

// A comment not posted yet whose line a push took out of the diff: its text stays to copy until it is discarded.
export const ApartLineDraft = ({ draftKey, head }: { draftKey: string; head: string }) => {
  const draft = useLineDraft(draftKey);
  if (!draft) return null;
  return (
    <li className="space-y-1">
      <p className="text-xs text-muted-foreground">
        Not posted: <LinePlace at={draft} head={head} />
      </p>
      <div className="flex items-start justify-between gap-2">
        <p dir="auto" className="min-w-0 text-sm break-words whitespace-pre-wrap">
          {draft.text}
        </p>
        <Button type="button" variant="ghost" size="sm" onClick={() => dropLineDraft(draftKey)}>
          Discard
        </Button>
      </div>
    </li>
  );
};
