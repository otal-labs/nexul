import { failureLabels, type EvidenceItem, type FailureLabel } from "@nexul/client-core/ticketEvidence";

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useClassifyTest } from "@/hooks/TicketEvidenceHooks";

// A person's label overrides the play's, and a later classify run reads it (ADR 0284).
export const FailureLabelSelect = ({ ticketId, test }: { ticketId: string; test: EvidenceItem }) => {
  const classify = useClassifyTest(ticketId);
  return (
    <Select
      value={test.classification ?? ""}
      onValueChange={(label) => classify.mutate({ resultId: test.id, label: label as FailureLabel })}
      disabled={classify.isPending}
    >
      <SelectTrigger aria-label="Why it failed" className="h-7 w-fit gap-1 px-2 text-xs pointer-coarse:h-11">
        <SelectValue placeholder="Label why" />
      </SelectTrigger>
      <SelectContent>
        {Object.entries(failureLabels).map(([value, label]) => (
          <SelectItem key={value} value={value}>
            {label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
};
