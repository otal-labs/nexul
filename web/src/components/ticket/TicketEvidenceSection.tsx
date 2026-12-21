import { CircleCheck, CircleX, FileText, GitPullRequestIcon, History, ListChecks, ShieldCheck } from "lucide-react";

import { isStalePass, shortDeployId, shortSha, type EvidenceItem } from "@nexul/client-core/ticketEvidence";

import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";
import { MessageImage } from "@/components/chat/MessageImage";
import { ChecksBadge } from "@/components/codereview/ChecksBadge";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { microheaderClass } from "@/components/Microheader";
import { EvidenceRow as Row } from "@/components/ticket/EvidenceRow";
import { FailureLabelSelect } from "@/components/ticket/FailureLabelSelect";
import { TicketCIReportRow } from "@/components/ticket/TicketCIReportRow";
import { NoFillBadge } from "@/components/ui/badge";
import { useFetchTicketEvidence } from "@/hooks/TicketEvidenceHooks";
import { cn } from "@/lib/utils";
import { attachmentPath } from "@/models/Attachment";
import { CheckState } from "@/models/CodeReview";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface TicketEvidenceSectionProps {
  ticketId: string;
}

const Meta = ({ item, heads }: { item: EvidenceItem; heads: string[] }) => (
  <p className="flex flex-wrap items-center gap-x-2 gap-y-0.5 font-mono text-xs text-muted-foreground tabular-nums">
    {item.author && <span>{item.author}</span>}
    <span>{item.heads.length > 0 ? item.heads.map(shortSha).join(", ") : "commit unknown"}</span>
    <span>{formatRelativeTime(item.created_at)}</span>
    {item.stale && (
      <span className="inline-flex items-center gap-1 text-warning">
        <History className="size-3" aria-hidden />
        {heads.length > 0 ? "older commit" : "no pull request now"}
      </span>
    )}
  </p>
);

// A history row leaves its screenshots to the thread, so a long history stays a list of lines.
const TestRow = ({ ticketId, test, heads, history }: { ticketId: string; test: EvidenceItem; heads: string[]; history?: boolean }) => (
  <Row icon={test.passed ? CircleCheck : CircleX} iconClass={test.passed ? "text-success" : "text-destructive"} stale={test.stale}>
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <p className="text-sm">
        {test.passed ? "Test passed" : "Test failed"}
        {test.by_agent && <span className="text-muted-foreground"> · Verified by AI</span>}
      </p>
      {!test.passed && <FailureLabelSelect ticketId={ticketId} test={test} />}
    </div>
    <Meta item={test} heads={heads} />
    {test.deploy_id && (
      <p className="font-mono text-xs break-all text-muted-foreground tabular-nums">
        tested on {test.commit && `${shortSha(test.commit)} · `}deploy {shortDeployId(test.deploy_id)}
      </p>
    )}
    {history && test.note && <DiscordMarkdown text={test.note} maxLines={6} className="text-xs text-muted-foreground" />}
    {!history && test.attachments.length > 0 && (
      <div className="grid grid-cols-2 gap-2 pt-1">
        {test.attachments.slice(0, 2).map((id) => (
          <MessageImage key={id} src={attachmentPath(id)} alt="Test screenshot" />
        ))}
      </div>
    )}
  </Row>
);

// Checks, CI test reports, the newest test result and the newest agent note, each named by its commits (ADR 0225, 0280).
export const TicketEvidenceSection = ({ ticketId }: TicketEvidenceSectionProps) => {
  const { data, error } = useFetchTicketEvidence(ticketId);
  if (error) return <ErrorDisplay error={error} title="Couldn't load evidence." />;
  if (!data || (data.checks.length === 0 && !data.test && !data.note && !data.checklist && data.reports.length === 0)) return null;

  return (
    <section aria-labelledby="ticket-evidence" className="space-y-3">
      <div className="flex items-center gap-2 px-2 pb-1">
        <h2 id="ticket-evidence" className={microheaderClass}>
          Evidence
        </h2>
        {data.proven && (
          <NoFillBadge icon={ShieldCheck} color="text-success" className="ml-auto" title="Checks pass, the test passed and note sit on the current head, and every line in the Definition of done section is ticked">
            proven
          </NoFillBadge>
        )}
      </div>
      {isStalePass(data) && (
        <InlineNotice tone="warning" title="Passed on an older commit">
          The pull request has new commits since this pass. Test it again before it merges.
        </InlineNotice>
      )}
      <EnterList className="divide-y divide-border rounded-md border border-border bg-card">
        {data.checks.map((check) => (
          <Row key={`${check.owner}/${check.repo}#${check.number}`} icon={GitPullRequestIcon} iconClass="text-muted-foreground">
            <p className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="min-w-0 flex-1 truncate font-mono text-sm tabular-nums">
                {check.owner}/{check.repo}#{check.number}
              </span>
              {check.state === CheckState.None && <span className="text-xs text-muted-foreground">no checks</span>}
              <ChecksBadge checks={check.state} runs={[]} />
            </p>
            {check.head_sha && <p className="font-mono text-xs text-muted-foreground tabular-nums">{shortSha(check.head_sha)}</p>}
            {check.failed_url && (
              <a href={check.failed_url} target="_blank" rel="noreferrer" className="text-xs text-muted-foreground underline-offset-2 hover:underline">
                Open the failed check
              </a>
            )}
          </Row>
        ))}
        {data.reports.map((report) => (
          <TicketCIReportRow key={report.id} report={report} />
        ))}
        {data.test && <TestRow ticketId={ticketId} test={data.test} heads={data.heads} />}
        {data.note && (
          <Row icon={FileText} iconClass="text-muted-foreground" stale={data.note.stale}>
            <p dir="auto" className="line-clamp-2 text-sm">
              {data.note.summary}
            </p>
            <Meta item={data.note} heads={data.heads} />
          </Row>
        )}
        {data.checklist && (
          <Row icon={ListChecks} iconClass={data.checklist.done === data.checklist.total ? "text-success" : "text-muted-foreground"}>
            <p className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="min-w-0 flex-1 text-sm">Definition of done</span>
              <span className="font-mono text-xs text-muted-foreground tabular-nums">
                {data.checklist.done} of {data.checklist.total} ticked
              </span>
            </p>
          </Row>
        )}
      </EnterList>
      {data.tests.length > 1 && (
        <>
          <h3 id="ticket-test-history" className={cn(microheaderClass, "px-2 pt-2")}>
            Test history
          </h3>
          <EnterList aria-labelledby="ticket-test-history" className="divide-y divide-border rounded-md border border-border bg-card">
            {data.tests.map((test) => (
              <TestRow key={test.id} ticketId={ticketId} test={test} heads={data.heads} history />
            ))}
          </EnterList>
        </>
      )}
    </section>
  );
};
