import { isStalePass, type TicketEvidence } from "@nexul/client-core/ticketEvidence";

import { ChecklistRow, NoteRow, ReportRow, TestRow } from "@/components/board/TicketEvidenceRows";
import { TicketFold } from "@/components/board/TicketFold";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SectionHead } from "@/components/SectionHead";
import { CircleX, History, ListChecks, ShieldCheck, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchTicketEvidence } from "@/hooks/TicketEvidenceHooks";
import { cn } from "@/lib/utils";

const PROVEN = "Proven: checks pass, the test passed and the note sit on the current head, and the Definition of done is ticked";

// The section folded to a line: how the newest test went, failed suites, and how far the Definition of done is.
const summaryOf = (e: TicketEvidence): string => {
  const failedSuites = e.reports.filter((r) => r.failed > 0).length;
  const testLine = e.test && (e.test.passed ? "Test passed" : "Test failed");
  return (
    [
      e.proven && "Proven",
      isStalePass(e) ? "Passed on an older commit" : !e.proven && testLine,
      failedSuites > 0 && `${failedSuites} ${failedSuites === 1 ? "suite" : "suites"} failed`,
      e.checklist && `${e.checklist.done} of ${e.checklist.total} ticked`,
    ]
      .filter(Boolean)
      .join(" · ") || "Reports and notes"
  );
};

const markOf = (e: TicketEvidence): { icon: Glyph; color: string } => {
  if (e.proven) return { icon: ShieldCheck, color: "text-success" };
  if (e.test?.passed === false || e.reports.some((r) => r.failed > 0)) return { icon: CircleX, color: "text-destructive" };
  if (isStalePass(e)) return { icon: History, color: "text-warning" };
  return { icon: ListChecks, color: "text-soft-foreground" };
};

// CI test reports, the newest test result and agent note, and the Definition of done, each named by its commits
// (ADR 0225, 0258, 0280), as the web's Evidence section; nothing until the ticket has any.
export const TicketEvidenceSection = ({ ticketId, projectId }: { ticketId: string; projectId: string }) => {
  const { data, error } = useFetchTicketEvidence(ticketId);
  if (error && !data) return <ErrorDisplay error={error} className="px-1" />;
  if (!data || (!data.test && !data.note && !data.checklist && data.reports.length === 0)) return null;
  const summary = summaryOf(data);
  const mark = markOf(data);
  return (
    <Well>
      <TicketFold
        title="Evidence"
        sub={summary}
        label={`Evidence, ${data.proven ? PROVEN : summary}`}
        leading={<Icon as={mark.icon} className={cn("size-5", mark.color)} />}
      >
        {isStalePass(data) && (
          <Text className="px-4 pb-1 text-row text-muted-foreground">The pull request has new commits since this pass. Test it again before it merges.</Text>
        )}
        {data.test && <TestRow test={data.test} heads={data.heads} ticketId={ticketId} projectId={projectId} />}
        {data.note && <NoteRow note={data.note} heads={data.heads} />}
        {data.checklist && <ChecklistRow checklist={data.checklist} />}
        {data.reports.map((report) => (
          <ReportRow key={report.id} report={report} />
        ))}
        {data.tests.length > 1 && (
          <>
            <SectionHead className="px-4">Test history</SectionHead>
            {data.tests.map((test) => (
              <TestRow key={test.id} test={test} heads={data.heads} ticketId={ticketId} projectId={projectId} history />
            ))}
          </>
        )}
      </TicketFold>
    </Well>
  );
};
