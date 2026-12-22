import { showInvisible } from "@nexul/client-core/visibleText";
import { statusAt, type Approval, type ApprovalStatus } from "@nexul/client-core/approval";
import { useState } from "react";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useDecideApproval } from "@/hooks/ApprovalHooks";
import { formatSendTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { useClockStore } from "@/stores/clockStore";

const states: Record<ApprovalStatus, { dot: string; label: string }> = {
  pending: { dot: "bg-warning-mark", label: "Waiting for you" },
  approved: { dot: "bg-success", label: "Approved" },
  used: { dot: "bg-success", label: "Ran" },
  denied: { dot: "bg-destructive", label: "Denied" },
  expired: { dot: "bg-muted-foreground", label: "Expired" },
};

const detail = (a: Approval, status: ApprovalStatus, now: number): string => {
  if (status === "pending") return `did not run yet · expires ${formatSendTime(a.expires_at, now).toLowerCase()}`;
  if (status === "approved") return "runs once when the agent calls it again";
  if (status === "used") return "ran once";
  if (status === "denied") return a.reason ? `did not run · ${a.reason}` : "did not run";
  return "nobody answered, so it did not run";
};

const MAX_REASON = 500;

// One gated call: the tool, its exact arguments with hidden characters escaped, its state, and while it waits the answer.
export const ApprovalCard = ({ approval }: { approval: Approval }) => {
  const now = useClockStore((s) => s.now);
  const [reason, setReason] = useState("");
  const decide = useDecideApproval(approval);
  const status = statusAt(approval, now);
  const state = states[status];
  const answering = decide.isPending ? decide.variables.approve : undefined;
  const answer = (approve: boolean) => decide.mutate({ approve, reason: approve ? "" : reason.trim() });
  return (
    <View className="mx-4 gap-3 rounded-xl border border-border bg-card p-4">
      <View className="gap-1">
        <Text role="heading" className="text-body font-semibold">
          {`${approval.token_name} asks to run `}
          <Text className="font-mono text-body font-semibold">{approval.tool}</Text>
        </Text>
        <View className="flex-row items-center gap-2">
          <View className={cn("size-2 rounded-full", state.dot)} aria-hidden />
          <Text className="flex-1 text-xs text-muted-foreground">
            <Text className="text-xs font-medium text-foreground">{state.label}</Text>
            {` · ${detail(approval, status, now)}`}
          </Text>
        </View>
      </View>
      <View className="gap-1.5">
        <Microheader>Arguments</Microheader>
        <View className="rounded-md bg-surface-2 p-2.5">
          <Text selectable className="font-mono text-xs leading-4">
            {showInvisible(JSON.stringify(approval.arguments, null, 2))}
          </Text>
        </View>
      </View>
      {status === "pending" && (
        <View className="gap-2">
          <Textarea
            aria-label="Reason, if you deny it"
            placeholder="Reason, if you deny it. Told to the agent"
            value={reason}
            onChangeText={setReason}
            maxLength={MAX_REASON}
            numberOfLines={3}
            className="text-body"
          />
          {decide.error && <ErrorDisplay error={decide.error} className="px-0" />}
          <View className="flex-row flex-wrap justify-end gap-2">
            <Button variant="outline" aria-label={`Deny ${approval.tool}`} aria-busy={answering === false} disabled={decide.isPending} onPress={() => answer(false)}>
              <Text>{answering === false ? "Denying…" : "Deny"}</Text>
            </Button>
            <Button aria-label={`Approve ${approval.tool} once`} aria-busy={answering === true} disabled={decide.isPending} onPress={() => answer(true)}>
              <Text>{answering === true ? "Approving…" : "Approve once"}</Text>
            </Button>
          </View>
        </View>
      )}
    </View>
  );
};
