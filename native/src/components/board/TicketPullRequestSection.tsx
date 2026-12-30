import { Linking, View } from "react-native";

import { shortSha, type EvidenceCheck } from "@nexul/client-core/ticketEvidence";
import { pullRequestURL } from "@nexul/client-core/ticketLane";

import { OutLink } from "@/components/board/TicketEvidenceRows";
import { Row } from "@/components/Row";
import { StatusDone, CircleDashed, StatusCancelled, ExternalLink, GitPullRequest, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchTicketEvidence } from "@/hooks/TicketEvidenceHooks";
import { cn } from "@/lib/utils";

const CHECKS: Record<EvidenceCheck["state"], { icon: Glyph; color: string; label: string }> = {
  passing: { icon: StatusDone, color: "text-success", label: "Checks passing" },
  failing: { icon: StatusCancelled, color: "text-destructive", label: "Checks failing" },
  pending: { icon: CircleDashed, color: "text-info", label: "Checks pending" },
  none: { icon: GitPullRequest, color: "text-muted-foreground", label: "No checks" },
};

const PullRequestRow = ({ check }: { check: EvidenceCheck }) => {
  const mark = CHECKS[check.state];
  const name = `${check.owner}/${check.repo}#${check.number}`;
  return (
    <>
      <Row
        inset
        role="link"
        aria-label={`Open ${name}, ${mark.label}`}
        leading={<Icon as={mark.icon} className={cn("size-5", mark.color)} />}
        title={name}
        sub={
          <Text numberOfLines={1} className="text-row text-muted-foreground">
            {mark.label}
            {check.head_sha && <Text className="font-mono text-micro text-muted-foreground">{` · ${shortSha(check.head_sha)}`}</Text>}
          </Text>
        }
        trailing={<Icon as={ExternalLink} className="size-4 text-faint" />}
        onPress={() => void Linking.openURL(pullRequestURL(check))}
      />
      {check.failed_url && (
        <View className="pl-12 pr-4">
          <OutLink url={check.failed_url} label="Open the failed check" />
        </View>
      )}
    </>
  );
};

// The ticket's pull requests with how their checks stand on the newest commit; a tap opens it where it lives.
export const TicketPullRequestSection = ({ ticketId }: { ticketId: string }) => {
  const { data } = useFetchTicketEvidence(ticketId);
  const checks = data?.checks ?? [];
  if (checks.length === 0) return null;
  return (
    <Well title={checks.length === 1 ? "Pull request" : "Pull requests"}>
      {checks.map((check) => (
        <PullRequestRow key={`${check.owner}/${check.repo}#${check.number}`} check={check} />
      ))}
    </Well>
  );
};
