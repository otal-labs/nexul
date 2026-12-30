import { useLocalSearchParams, useRouter } from "expo-router";

import { failureLabels, type FailureLabel } from "@nexul/client-core/ticketEvidence";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PickerRow } from "@/components/PickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { useClassifyTest, useFetchTicketEvidence } from "@/hooks/TicketEvidenceHooks";

// The web's five labels for why a test failed (ADR 0284); a person's label overrides the play's.
export const FailureLabelPickerScreen = () => {
  const router = useRouter();
  const { ticketId, resultId } = useLocalSearchParams<{ ticketId: string; resultId: string }>();
  const { data, error, isPending } = useFetchTicketEvidence(ticketId);
  const classify = useClassifyTest(ticketId);
  const result = data?.tests.find((t) => t.id === resultId);

  const pick = (label: FailureLabel) => {
    if (label === result?.classification) return router.back();
    classify.mutate({ resultId, label }, { onSuccess: () => router.back() });
  };

  return (
    <SheetBody role="radiogroup">
      <SheetTitle title="Why it failed" />
      {isPending && <Skeleton message="Loading the result" rows={5} />}
      {error && <ErrorDisplay error={error} />}
      {classify.error && <ErrorDisplay error={classify.error} />}
      {data && !result && <EmptyState size="compact" title="This test result is gone" message="It was removed from the ticket's evidence." />}
      {result &&
        (Object.entries(failureLabels) as [FailureLabel, string][]).map(([value, label]) => (
          <PickerRow key={value} label={label} selected={value === result.classification} disabled={classify.isPending} onPress={() => pick(value)} />
        ))}
    </SheetBody>
  );
};
