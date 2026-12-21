import ChevronDown from "lucide-react-native/icons/chevron-down";
import CircleAlert from "lucide-react-native/icons/circle-alert";
import CircleCheck from "lucide-react-native/icons/circle-check";
import CircleDashed from "lucide-react-native/icons/circle-dashed";
import CircleX from "lucide-react-native/icons/circle-x";
import FileText from "lucide-react-native/icons/file-text";
import GitPullRequest from "lucide-react-native/icons/git-pull-request";
import History from "lucide-react-native/icons/history";
import ListChecks from "lucide-react-native/icons/list-checks";
import ShieldCheck from "lucide-react-native/icons/shield-check";
import type { LucideIcon } from "lucide-react-native";
import { Children, type ReactNode } from "react";
import { useRouter } from "expo-router";
import { Linking, Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { formatDurationMs } from "@nexul/client-core/duration";
import {
  failureLabels,
  flakeLabel,
  isStalePass,
  reportCounts,
  runHost,
  shortDeployId,
  shortSha,
  type CIReport,
  type EvidenceCheck,
  type EvidenceItem,
} from "@nexul/client-core/ticketEvidence";

import { ActionButton } from "@/components/action/ActionButton";
import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";
import { MessageImage } from "@/components/chat/MessageImage";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Microheader } from "@/components/Microheader";
import { RelativeTime } from "@/components/RelativeTime";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchTicketEvidence } from "@/hooks/TicketEvidenceHooks";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import { attachmentPath } from "@/models/Attachment";

const shownFailures = 5;

// The web's evidence row: the icon in the status hue, the words plain; a stale row says so in words, never faded.
const Row = ({ icon, iconClass, children }: { icon: LucideIcon; iconClass: string; children: ReactNode }) => (
  <View className="flex-row gap-3 px-4 py-3">
    <Icon as={icon} className={cn("mt-0.5 size-4", iconClass)} />
    <View className="min-w-0 flex-1 gap-1">{children}</View>
  </View>
);

const Meta = ({ children }: { children: ReactNode }) => <Text className="font-mono text-xs text-muted-foreground">{children}</Text>;

const Stale = ({ label = "older commit" }: { label?: string }) => (
  <View className="flex-row items-center gap-1">
    <Icon as={History} className="size-3 text-warning" />
    <Text className="text-xs text-warning">{label}</Text>
  </View>
);

// A link out to the CI's own page; its host is shown beside it, since anyone's pull request writes the address.
const OutLink = ({ url, label }: { url: string; label: string }) => (
  <Pressable role="link" onPress={() => void Linking.openURL(url)} className="min-h-11 flex-row flex-wrap items-center gap-x-2">
    <Text className="text-xs text-muted-foreground underline">{label}</Text>
    <Text className="font-mono text-xs text-muted-foreground">{runHost(url)}</Text>
  </Pressable>
);

const checkMark: Record<EvidenceCheck["state"], { icon: LucideIcon; iconClass: string; label: string }> = {
  passing: { icon: CircleCheck, iconClass: "text-success", label: "checks passing" },
  failing: { icon: CircleX, iconClass: "text-destructive", label: "checks failing" },
  pending: { icon: CircleDashed, iconClass: "text-info", label: "checks pending" },
  none: { icon: GitPullRequest, iconClass: "text-muted-foreground", label: "no checks" },
};

const CheckRow = ({ check }: { check: EvidenceCheck }) => {
  const mark = checkMark[check.state];
  return (
    <Row icon={mark.icon} iconClass={mark.iconClass}>
      <View className="flex-row flex-wrap items-baseline gap-x-3">
        <Text className="min-w-0 shrink font-mono text-sm">
          {check.owner}/{check.repo}#{check.number}
        </Text>
        <Text className="text-xs text-muted-foreground">{mark.label}</Text>
      </View>
      {check.head_sha && <Meta>{shortSha(check.head_sha)}</Meta>}
      {check.failed_url && <OutLink url={check.failed_url} label="Open the failed check" />}
    </Row>
  );
};

// A suite that failed, then one where nothing passed (all skipped hides as green), then a pass.
const reportMark = (r: CIReport) => {
  if (r.failed > 0) return { icon: CircleX, iconClass: "text-destructive" };
  if (r.passed === 0) return { icon: CircleAlert, iconClass: "text-warning" };
  return { icon: CircleCheck, iconClass: "text-success" };
};

// Names and messages are any contributor's text: plain, never markdown (ADR 0280).
const ReportRow = ({ report }: { report: CIReport }) => {
  const more = report.failed - Math.min(report.failed_tests.length, shownFailures);
  return (
    <Row {...reportMark(report)}>
      <View className="flex-row flex-wrap items-baseline gap-x-3">
        <Text className="min-w-0 shrink font-mono text-sm">{report.suite}</Text>
        <Text className="text-xs text-muted-foreground">{reportCounts(report)}</Text>
      </View>
      <View className="flex-row flex-wrap items-center gap-x-2">
        <Meta>
          {report.repository}@{shortSha(report.commit)}
        </Meta>
        {report.branch && <Meta>{report.branch}</Meta>}
        {report.duration_ms > 0 && <Meta>{formatDurationMs(report.duration_ms)}</Meta>}
        <Meta>
          <RelativeTime iso={report.created_at} />
        </Meta>
        {report.stale && <Stale />}
      </View>
      {report.failed_tests.slice(0, shownFailures).map((t, i) => (
        <View key={`${i}-${t.name}`} className="gap-0.5">
          <Text className="font-mono text-xs">{t.name}</Text>
          {flakeLabel(t.flakiness) !== "" && <Text className={cn("text-xs", t.flakiness?.flaky ? "text-warning" : "text-muted-foreground")}>{flakeLabel(t.flakiness)}</Text>}
          {t.message && (
            <Text numberOfLines={3} className="text-xs text-muted-foreground">
              {t.message}
            </Text>
          )}
        </View>
      ))}
      {more > 0 && <Text className="text-xs text-muted-foreground">{more} more failed</Text>}
      {report.run_url && <OutLink url={report.run_url} label="Open the run" />}
    </Row>
  );
};

// Who recorded it, on which commits and when; stale once the pull request's head moved, or its pull request went.
const ItemMeta = ({ item, heads }: { item: EvidenceItem; heads: string[] }) => (
  <View className="flex-row flex-wrap items-center gap-x-2">
    {item.author !== "" && <Meta>{item.author}</Meta>}
    <Meta>{item.heads.length > 0 ? item.heads.map(shortSha).join(", ") : "commit unknown"}</Meta>
    <Meta>
      <RelativeTime iso={item.created_at} />
    </Meta>
    {item.stale && <Stale label={heads.length > 0 ? "older commit" : "no pull request now"} />}
  </View>
);

// A failed result's label as the button that opens the picker; a role that can't change it still reads the label.
const FailureLabelField = ({ test, ticketId, projectId }: { test: EvidenceItem; ticketId: string; projectId: string }) => {
  const router = useRouter();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const action = useActionState({ permission: "tickets:write", projectId });
  const label = test.classification ? failureLabels[test.classification] : "Label why";
  if (action.state === "hidden") return test.classification ? <Text className="text-sm text-muted-foreground">{label}</Text> : null;
  return (
    <ActionButton
      permission="tickets:write"
      projectId={projectId}
      verb="label why a test failed"
      name="Label why it failed"
      variant="outline"
      size="sm"
      className="-my-1 min-h-11"
      aria-label={`Why it failed, ${test.classification ? label : "not labelled"}${action.state === "live" ? ". Change" : ""}`}
      onPress={() => router.push({ pathname: "/board/failure-label", params: { ticketId, resultId: test.id } })}
    >
      <Text className={cn("text-sm", !test.classification && "text-muted-foreground")}>{label}</Text>
      {action.state === "live" && <ChevronDown size={14} color={String(muted)} />}
    </ActionButton>
  );
};

interface TestRowProps {
  test: EvidenceItem;
  heads: string[];
  ticketId: string;
  projectId: string;
  history?: boolean;
}

// A history row leaves its screenshots to the thread, so a long history stays a list of lines.
const TestRow = ({ test, heads, ticketId, projectId, history = false }: TestRowProps) => (
  <Row icon={test.passed ? CircleCheck : CircleX} iconClass={test.passed ? "text-success" : "text-destructive"}>
    <View className="flex-row flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <Text className="text-sm">
        {test.passed ? "Test passed" : "Test failed"}
        {test.by_agent && <Text className="text-sm text-muted-foreground"> · Verified by AI</Text>}
      </Text>
      {!test.passed && <FailureLabelField test={test} ticketId={ticketId} projectId={projectId} />}
    </View>
    <ItemMeta item={test} heads={heads} />
    {test.deploy_id && (
      <Meta>
        tested on {test.commit && `${shortSha(test.commit)} · `}deploy {shortDeployId(test.deploy_id)}
      </Meta>
    )}
    {history && test.note && <DiscordMarkdown text={test.note} maxLines={6} textClassName="text-xs leading-4 text-muted-foreground" />}
    {!history && test.attachments.length > 0 && (
      <View className="flex-row gap-2">
        {test.attachments.slice(0, 2).map((id) => (
          <View key={id} className="min-w-0 flex-1">
            <MessageImage src={attachmentPath(id)} alt="Test screenshot" />
          </View>
        ))}
      </View>
    )}
  </Row>
);

// Rows on one card with a hairline between them, whichever rows the evidence has.
const Card = ({ children }: { children: ReactNode }) => (
  <View className="overflow-hidden rounded-xl border border-border bg-card">
    {Children.toArray(children).map((row, i) => (
      <View key={i} className={cn(i > 0 && "border-t border-border")}>
        {row}
      </View>
    ))}
  </View>
);

// Checks, CI test reports, the newest test result and agent note, and the Definition of done, each named by its commits
// (ADR 0225, 0258, 0280), as the web's Evidence section; nothing until the ticket has any.
export const TicketEvidenceSection = ({ ticketId, projectId }: { ticketId: string; projectId: string }) => {
  const { data, error } = useFetchTicketEvidence(ticketId);
  if (error) return <ErrorDisplay error={error} className="px-0" />;
  if (!data || (data.checks.length === 0 && !data.test && !data.note && !data.checklist && data.reports.length === 0)) return null;
  return (
    <View className="gap-2">
      <View className="flex-row items-center gap-2 px-1">
        <Microheader>Evidence</Microheader>
        {data.proven && (
          <View className="ml-auto flex-row items-center gap-1" accessible aria-label="Proven: checks pass, the test passed and the note sit on the current head, and the Definition of done is ticked">
            <Icon as={ShieldCheck} className="size-3.5 text-success" />
            <Text className="text-xs text-success">proven</Text>
          </View>
        )}
      </View>
      {isStalePass(data) && (
        <View className="gap-1 rounded-xl border border-border bg-surface-2 p-4">
          <View className="flex-row items-start gap-2.5">
            <View className="mt-1.5 size-2.5 rounded-full bg-warning-mark" />
            <Text className="flex-1 font-semibold">Passed on an older commit</Text>
          </View>
          <Text className="text-sm text-muted-foreground">The pull request has new commits since this pass. Test it again before it merges.</Text>
        </View>
      )}
      <Card>
        {data.checks.map((check) => (
          <CheckRow key={`${check.owner}/${check.repo}#${check.number}`} check={check} />
        ))}
        {data.reports.map((report) => (
          <ReportRow key={report.id} report={report} />
        ))}
        {data.test && <TestRow test={data.test} heads={data.heads} ticketId={ticketId} projectId={projectId} />}
        {data.note && (
          <Row icon={FileText} iconClass="text-muted-foreground">
            <Text numberOfLines={2} className="text-sm">
              {data.note.summary}
            </Text>
            <ItemMeta item={data.note} heads={data.heads} />
          </Row>
        )}
        {data.checklist && (
          <Row icon={ListChecks} iconClass={data.checklist.done === data.checklist.total ? "text-success" : "text-muted-foreground"}>
            <View className="flex-row flex-wrap items-baseline gap-x-3">
              <Text className="min-w-0 flex-1 text-sm">Definition of done</Text>
              <Text className="font-mono text-xs text-muted-foreground">
                {data.checklist.done} of {data.checklist.total} ticked
              </Text>
            </View>
          </Row>
        )}
      </Card>
      {data.tests.length > 1 && (
        <View className="gap-2 pt-2">
          <Microheader className="px-1">Test history</Microheader>
          <Card>
            {data.tests.map((test) => (
              <TestRow key={test.id} test={test} heads={data.heads} ticketId={ticketId} projectId={projectId} history />
            ))}
          </Card>
        </View>
      )}
    </View>
  );
};
