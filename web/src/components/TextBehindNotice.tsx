import { InlineNotice } from "@/components/InlineNotice";
import { Button } from "@/components/ui/button";

interface TextBehindNoticeProps {
  onLoadTheirs: () => void;
}

// Warns, never blocks: Save beside the text still puts this person's version over the newer one.
export const TextBehindNotice = ({ onLoadTheirs }: TextBehindNoticeProps) => (
  <InlineNotice tone="warning" title="Someone else saved this text while you were editing">
    <p>Saving puts yours over it.</p>
    <Button type="button" size="sm" variant="outline" className="mt-2 h-7" onClick={onLoadTheirs}>
      Load theirs
    </Button>
  </InlineNotice>
);
