import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";

import { DISMISS_REASON_MAX } from "@nexul/client-core/secretFindings";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useDismissSecretFinding } from "@/hooks/SecretScanHooks";

// A dismissal takes why, as on the web; it stays for this commit and line, and Restore brings it back.
export const DismissFindingSheet = () => {
  const router = useRouter();
  const { projectId = "", id = "", where = "" } = useLocalSearchParams<{ projectId: string; id: string; where: string }>();
  const [reason, setReason] = useState("");
  const dismiss = useDismissSecretFinding(projectId);
  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title={`Dismiss ${where}?`} className="px-0 pb-0" />
      <Text className="text-body leading-[22px] text-muted-foreground">It stays dismissed for this commit and line, and you can restore it.</Text>
      <Textarea
        aria-label="Why"
        placeholder="A test fixture, or already rotated"
        value={reason}
        onChangeText={setReason}
        numberOfLines={2}
        maxLength={DISMISS_REASON_MAX}
        autoFocus
        className="text-body"
      />
      {dismiss.error && <ErrorDisplay error={dismiss.error} className="px-0" />}
      <ActionButton
        permission="repositories:findings"
        projectId={projectId}
        verb="dismiss secret findings"
        name="Dismiss"
        aria-busy={dismiss.isPending}
        disabled={reason.trim() === "" || dismiss.isPending}
        onPress={() => dismiss.mutate({ id, reason: reason.trim() }, { onSuccess: () => router.back() })}
      >
        <Text>{dismiss.isPending ? "Dismissing…" : "Dismiss"}</Text>
      </ActionButton>
      <Button variant="outline" disabled={dismiss.isPending} onPress={() => router.back()}>
        <Text>Cancel</Text>
      </Button>
    </SheetBody>
  );
};
