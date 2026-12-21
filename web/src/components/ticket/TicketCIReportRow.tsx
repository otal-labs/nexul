import { CircleAlert, CircleCheck, CircleX, History, Shuffle } from "lucide-react";

import { formatDurationMs } from "@nexul/client-core/duration";
import { flakeLabel, reportCounts, runHost, shortSha, type CIReport } from "@nexul/client-core/ticketEvidence";

import { EvidenceRow } from "@/components/ticket/EvidenceRow";
import { formatRelativeTime } from "@/utils/TimeUtility";

const shownFailures = 5;

// A suite that failed, then one where nothing passed (all skipped hides as green), then a pass.
const tone = (r: CIReport) => {
  if (r.failed > 0) return { icon: CircleX, iconClass: "text-destructive" };
  if (r.passed === 0) return { icon: CircleAlert, iconClass: "text-warning" };
  return { icon: CircleCheck, iconClass: "text-success" };
};

// Names and messages are any contributor's text: plain, escaped, never markdown (ADR 0280).
export const TicketCIReportRow = ({ report }: { report: CIReport }) => {
  const more = report.failed - Math.min(report.failed_tests.length, shownFailures);
  return (
    <EvidenceRow {...tone(report)} stale={report.stale}>
      <p className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
        <span className="min-w-0 truncate font-mono text-sm">{report.suite}</span>
        <span className="text-xs text-muted-foreground tabular-nums">{reportCounts(report)}</span>
      </p>
      <p className="flex flex-wrap items-center gap-x-2 gap-y-0.5 font-mono text-xs text-muted-foreground tabular-nums">
        <span className="break-all">
          {report.repository}@{shortSha(report.commit)}
        </span>
        {report.branch && <span className="break-all">{report.branch}</span>}
        {report.duration_ms > 0 && <span>{formatDurationMs(report.duration_ms)}</span>}
        <span>{formatRelativeTime(report.created_at)}</span>
        {report.stale && (
          <span className="inline-flex items-center gap-1 text-warning">
            <History className="size-3" aria-hidden />
            older commit
          </span>
        )}
      </p>
      {report.failed_tests.length > 0 && (
        <ul className="space-y-1 pt-1" aria-label={`Failed tests in ${report.suite}`}>
          {report.failed_tests.slice(0, shownFailures).map((t, i) => (
            <li key={`${i}-${t.name}`} className="min-w-0 text-xs">
              <p className="font-mono break-words text-foreground">{t.name}</p>
              {flakeLabel(t.flakiness) && (
                <p className={`inline-flex items-center gap-1 tabular-nums ${t.flakiness?.flaky ? "text-warning" : "text-muted-foreground"}`}>
                  {t.flakiness?.flaky && <Shuffle className="size-3" aria-hidden />}
                  {flakeLabel(t.flakiness)}
                </p>
              )}
              {t.message && <p className="line-clamp-3 break-words whitespace-pre-wrap text-muted-foreground">{t.message}</p>}
            </li>
          ))}
        </ul>
      )}
      {more > 0 && <p className="text-xs text-muted-foreground tabular-nums">{more} more failed</p>}
      {report.run_url && (
        <p className="flex min-w-0 flex-wrap items-baseline gap-x-2 text-xs text-muted-foreground">
          <a href={report.run_url} target="_blank" rel="noopener noreferrer nofollow" className="underline-offset-2 hover:underline">
            Open the run
          </a>
          <span className="font-mono break-all">{runHost(report.run_url)}</span>
        </p>
      )}
    </EvidenceRow>
  );
};
