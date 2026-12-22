import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";

import { DISMISS_REASON_MAX } from "@nexul/client-core/secretFindings";

import { ConfirmSheet } from "@/components/ConfirmSheet";
import { Textarea } from "@/components/ui/textarea";
import { useDismissSecretFinding } from "@/hooks/SecretScanHooks";

// A dismissal takes why, as on the web; it stays for this commit and line, and Restore brings it back.
export const DismissFindingSheet = () => {
  const router = useRouter();
  const { projectId = "", id = "", where = "" } = useLocalSearchParams<{ projectId: string; id: string; where: string }>();
  const [reason, setReason] = useState("");
  const dismiss = useDismissSecretFinding(projectId);
  return (
    <ConfirmSheet
      title={`Dismiss ${where}?`}
      message="It stays dismissed for this commit and line, and you can restore it."
      mutation={dismiss}
      permission="repositories:findings"
      projectId={projectId}
      verb="dismiss secret findings"
      name="Dismiss"
      busyLabel="Dismissing…"
      disabled={reason.trim() === "" || dismiss.isPending}
      onPress={() => dismiss.mutate({ id, reason: reason.trim() }, { onSuccess: () => router.back() })}
    >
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
    </ConfirmSheet>
  );
};
