import { showInvisible } from "@nexul/client-core/visibleText";
import { expiredDetail, statusAt, type Approval, type ApprovalStatus } from "@nexul/client-core/approval";
import { memo, useState } from "react";
import { View } from "react-native";

import { TicketFold } from "@/components/board/TicketFold";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { StatusDone, CircleQuestionMark, StatusCancelled, Clock, Code, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useDecideApproval } from "@/hooks/ApprovalHooks";
import { formatSendTime } from "@/lib/time";
import { cn } from "@/lib/utils";
import { useClockStore } from "@/stores/clockStore";

const states: Record<ApprovalStatus, { icon: Glyph; ink: string; label: string }> = {
  pending: { icon: CircleQuestionMark, ink: "text-brand", label: "Waiting for you" },
  approved: { icon: StatusDone, ink: "text-success", label: "Approved" },
  used: { icon: StatusDone, ink: "text-success", label: "Ran" },
  denied: { icon: StatusCancelled, ink: "text-destructive", label: "Denied" },
  expired: { icon: Clock, ink: "text-muted-foreground", label: "Expired" },
};

const detail = (a: Approval, status: ApprovalStatus, now: number): string => {
  if (status === "pending") return `did not run yet · expires ${formatSendTime(a.expires_at, now).toLowerCase()}`;
  if (status === "approved") return "runs once when the agent calls it again";
  if (status === "used") return "ran once";
  if (status === "denied") return a.reason ? `did not run · ${a.reason}` : "did not run";
  return expiredDetail(a);
};

const MAX_REASON = 500;

const Arguments = ({ approval }: { approval: Approval }) => (
  <View className="mx-4 rounded-lg bg-secondary p-3">
    <Text selectable className="font-mono text-micro">
      {showInvisible(JSON.stringify(approval.arguments, null, 2))}
    </Text>
  </View>
);

// The answer to a waiting call. The reason goes with a denial alone.
const Answer = ({ approval, lead }: { approval: Approval; lead: boolean }) => {
  const [reason, setReason] = useState("");
  const decide = useDecideApproval(approval);
  const answering = decide.isPending ? decide.variables.approve : undefined;
  const answer = (approve: boolean) => decide.mutate({ approve, reason: approve ? "" : reason.trim() });
  return (
    <View className="gap-2.5 px-4 pt-3">
      <Textarea
        aria-label="Reason, if you deny it"
        placeholder="Reason, if you deny it. Told to the agent"
        value={reason}
        onChangeText={setReason}
        maxLength={MAX_REASON}
        numberOfLines={3}
        className="min-h-12"
      />
      {decide.error && <ErrorDisplay error={decide.error} className="px-0" />}
      <View className="flex-row gap-2.5">
        <Button variant="outline" className="flex-1 px-3" aria-label={`Deny ${approval.tool}`} aria-busy={answering === false} disabled={decide.isPending} onPress={() => answer(false)}>
          <Text>{answering === false ? "Denying…" : "Deny"}</Text>
        </Button>
        <Button
          variant={lead ? "default" : "outline"}
          className="flex-1 px-3"
          aria-label={`Approve ${approval.tool} once`}
          aria-busy={answering === true}
          disabled={decide.isPending}
          onPress={() => answer(true)}
        >
          <Text>{answering === true ? "Approving…" : "Approve once"}</Text>
        </Button>
      </View>
    </View>
  );
};

interface ApprovalCardProps {
  approval: Approval;
  // The first one waiting, whose Approve is the screen's one primary act.
  lead: boolean;
}

// One gated call: who asks to run what, how it stands, and its exact arguments with hidden characters escaped, folded once it is settled.
export const ApprovalCard = memo(({ approval, lead }: ApprovalCardProps) => {
  const now = useClockStore((s) => s.now);
  const status = statusAt(approval, now);
  const state = states[status];
  const waiting = status === "pending";
  return (
    <View className={cn("mx-4 mb-3.5 overflow-hidden rounded-xl bg-card pt-3.5", waiting ? "pb-4" : "pb-1")}>
      <View className="flex-row gap-3 px-4 pb-3">
        <Icon as={state.icon} className={cn("mt-0.5 size-5", state.ink)} />
        <View className="min-w-0 flex-1 gap-0.5">
          <Text role="heading" className="text-body font-medium">
            {`${approval.token_name} asks to run `}
            <Text className="font-mono text-label font-medium">{approval.tool}</Text>
          </Text>
          <Text className="text-row text-muted-foreground">
            <Text className="text-row font-medium">{state.label}</Text>
            {` · ${detail(approval, status, now)}`}
          </Text>
        </View>
      </View>
      {waiting && <Arguments approval={approval} />}
      {waiting && <Answer approval={approval} lead={lead} />}
      {!waiting && (
        <TicketFold title="Arguments" leading={<Icon as={Code} className="size-5 text-soft-foreground" />}>
          <Arguments approval={approval} />
          <View className="h-3" />
        </TicketFold>
      )}
    </View>
  );
});
ApprovalCard.displayName = "ApprovalCard";
