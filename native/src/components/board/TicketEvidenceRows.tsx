import type { ReactNode } from "react";
import { useRouter } from "expo-router";
import { Linking, Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { formatDurationMs } from "@nexul/client-core/duration";
import { failureLabels, flakeLabel, reportCounts, runHost, shortDeployId, shortSha, type CIReport, type EvidenceChecklist, type EvidenceItem } from "@nexul/client-core/ticketEvidence";

import { ActionButton } from "@/components/action/ActionButton";
import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";
import { MessageImage } from "@/components/chat/MessageImage";
import { RelativeTime } from "@/components/RelativeTime";
import { ChevronDown, CircleAlert, CircleCheck, CircleX, FileText, type Glyph, History, ListChecks } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import { attachmentPath } from "@/models/Attachment";

const shownFailures = 5;

// The web's evidence row: the icon in the status hue, the words plain; a stale row says so in words, never faded.
const EvidenceRow = ({ icon, iconClass, children }: { icon: Glyph; iconClass: string; children: ReactNode }) => (
  <View className="flex-row gap-3 px-4 py-2.5">
    <Icon as={icon} className={cn("mt-px size-[18px]", iconClass)} />
    <View className="min-w-0 flex-1 gap-1">{children}</View>
  </View>
);

const Meta = ({ children }: { children: ReactNode }) => <Text className="text-row tabular-nums text-muted-foreground">{children}</Text>;

// A commit or a deploy id, which people copy.
const Hash = ({ children }: { children: ReactNode }) => (
  <Text selectable className="font-mono text-micro text-muted-foreground">
    {children}
  </Text>
);

const Stale = ({ label = "older commit" }: { label?: string }) => (
  <View className="flex-row items-center gap-1">
    <Icon as={History} className="size-3.5 text-warning" />
    <Text className="text-row text-warning">{label}</Text>
  </View>
);

// A link out to the CI's own page; its host is shown beside it, since anyone's pull request writes the address.
export const OutLink = ({ url, label }: { url: string; label: string }) => (
  <Pressable role="link" onPress={() => void Linking.openURL(url)} className="min-h-11 flex-row flex-wrap items-center gap-x-2">
    <Text className="text-row text-muted-foreground underline">{label}</Text>
    <Text className="font-mono text-micro text-muted-foreground">{runHost(url)}</Text>
  </Pressable>
);

// A suite that failed, then one where nothing passed (all skipped hides as green), then a pass.
const reportMark = (r: CIReport) => {
  if (r.failed > 0) return { icon: CircleX, iconClass: "text-destructive" };
  if (r.passed === 0) return { icon: CircleAlert, iconClass: "text-warning" };
  return { icon: CircleCheck, iconClass: "text-success" };
};

// Names and messages are any contributor's text: plain, never markdown (ADR 0280).
export const ReportRow = ({ report }: { report: CIReport }) => {
  const more = report.failed - Math.min(report.failed_tests.length, shownFailures);
  return (
    <EvidenceRow {...reportMark(report)}>
      <View className="flex-row flex-wrap items-baseline gap-x-3">
        <Text className="min-w-0 shrink text-label font-medium">{report.suite}</Text>
        <Text className="text-row text-muted-foreground">{reportCounts(report)}</Text>
      </View>
      <View className="flex-row flex-wrap items-center gap-x-2">
        <Meta>{report.repository}</Meta>
        <Hash>{shortSha(report.commit)}</Hash>
        {report.branch && <Meta>{report.branch}</Meta>}
        {report.duration_ms > 0 && <Meta>{formatDurationMs(report.duration_ms)}</Meta>}
        <Meta>
          <RelativeTime iso={report.created_at} />
        </Meta>
        {report.stale && <Stale />}
      </View>
      {report.failed_tests.slice(0, shownFailures).map((t, i) => (
        <View key={`${i}-${t.name}`} className="gap-0.5">
          <Text className="font-mono text-micro">{t.name}</Text>
          {flakeLabel(t.flakiness) !== "" && <Text className={cn("text-row", t.flakiness?.flaky ? "text-warning" : "text-muted-foreground")}>{flakeLabel(t.flakiness)}</Text>}
          {t.message && (
            <Text numberOfLines={3} className="text-row text-muted-foreground">
              {t.message}
            </Text>
          )}
        </View>
      ))}
      {more > 0 && <Text className="text-row text-muted-foreground">{more} more failed</Text>}
      {report.run_url && <OutLink url={report.run_url} label="Open the run" />}
    </EvidenceRow>
  );
};

// Who recorded it, on which commits and when; stale once the pull request's head moved, or its pull request went.
const ItemMeta = ({ item, heads }: { item: EvidenceItem; heads: string[] }) => (
  <View className="flex-row flex-wrap items-center gap-x-2">
    {item.author !== "" && <Meta>{item.author}</Meta>}
    {item.heads.length > 0 && <Hash>{item.heads.map(shortSha).join(", ")}</Hash>}
    {item.heads.length === 0 && <Meta>commit unknown</Meta>}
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
  if (action.state === "hidden") return test.classification ? <Text className="text-label text-muted-foreground">{label}</Text> : null;
  return (
    <ActionButton
      permission="tickets:write"
      projectId={projectId}
      verb="label why a test failed"
      name="Label why it failed"
      variant="outline"
      size="sm"
      hitSlop={4}
      aria-label={`Why it failed, ${test.classification ? label : "not labelled"}${action.state === "live" ? ". Change" : ""}`}
      onPress={() => router.push({ pathname: "/board/failure-label", params: { ticketId, resultId: test.id } })}
    >
      <Text className={cn("text-label", !test.classification && "text-muted-foreground")}>{label}</Text>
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
export const TestRow = ({ test, heads, ticketId, projectId, history = false }: TestRowProps) => (
  <EvidenceRow icon={test.passed ? CircleCheck : CircleX} iconClass={test.passed ? "text-success" : "text-destructive"}>
    <View className="flex-row flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <Text className="text-label">
        {test.passed ? "Test passed" : "Test failed"}
        {test.by_agent && <Text className="text-label text-muted-foreground"> · Verified by AI</Text>}
      </Text>
      {!test.passed && <FailureLabelField test={test} ticketId={ticketId} projectId={projectId} />}
    </View>
    <ItemMeta item={test} heads={heads} />
    {test.deploy_id && (
      <Meta>
        tested on {test.commit && `${shortSha(test.commit)} · `}deploy {shortDeployId(test.deploy_id)}
      </Meta>
    )}
    {history && test.note && <DiscordMarkdown text={test.note} maxLines={6} textClassName="text-row text-muted-foreground" />}
    {!history && test.attachments.length > 0 && (
      <View className="flex-row gap-2">
        {test.attachments.slice(0, 2).map((id) => (
          <View key={id} className="min-w-0 flex-1">
            <MessageImage src={attachmentPath(id)} alt="Test screenshot" />
          </View>
        ))}
      </View>
    )}
  </EvidenceRow>
);

export const NoteRow = ({ note, heads }: { note: EvidenceItem; heads: string[] }) => (
  <EvidenceRow icon={FileText} iconClass="text-muted-foreground">
    <Text numberOfLines={2} className="text-label">
      {note.summary}
    </Text>
    <ItemMeta item={note} heads={heads} />
  </EvidenceRow>
);

export const ChecklistRow = ({ checklist }: { checklist: EvidenceChecklist }) => (
  <EvidenceRow icon={ListChecks} iconClass={checklist.done === checklist.total ? "text-success" : "text-muted-foreground"}>
    <View className="flex-row flex-wrap items-baseline gap-x-3">
      <Text className="min-w-0 flex-1 text-label">Definition of done</Text>
      <Meta>
        {checklist.done} of {checklist.total} ticked
      </Meta>
    </View>
  </EvidenceRow>
);
