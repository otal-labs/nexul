import { ListChecks, Sparkles, Square } from "lucide-react";
import { Link } from "react-router";

import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";
import { InlineNotice } from "@/components/InlineNotice";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { useSummarise } from "@/hooks/CallNotesHooks";
import { useSummaryPlayOff } from "@/hooks/PlayHooks";
import { useSummaryDocDialog } from "@/hooks/useSummaryDocDialog";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { agentPlayPath } from "@/models/Agent";
import type { TranscriptReading } from "@/models/CallNotes";

// What the call decided, written by the agent of whoever switched notes on: the notice named that agent and no other.
export const CallSummarySection = ({ transcript }: { transcript: TranscriptReading }) => {
  const { summary, can_summarise: canSummarise, total } = transcript;
  const summarise = useSummarise(transcript.id);
  const makeDoc = useSummaryDocDialog();
  const off = useSummaryPlayOff();
  const wsPath = useWorkspacePath();
  const writing = summary?.state === "writing";
  const text = summary?.text ?? "";
  if (!summary && !canSummarise && !off) return null;
  return (
    <section aria-label="Summary" className="max-w-3xl space-y-3">
      <div className="flex min-h-8 flex-wrap items-center gap-2">
        <Microheader>Summary</Microheader>
        <span className="flex-1" />
        {text !== "" && makeDoc && (
          <Button variant="outline" size="sm" onClick={() => makeDoc(text)}>
            <ListChecks aria-hidden />
            Make tickets
          </Button>
        )}
        {writing && (
          <Button variant="outline" size="sm" loading={summarise.isPending} onClick={() => summarise.mutate(false)}>
            <Square aria-hidden />
            Stop
          </Button>
        )}
        {canSummarise && !writing && total > 0 && (
          <Button variant="outline" size="sm" loading={summarise.isPending} onClick={() => summarise.mutate(true)}>
            <Sparkles aria-hidden />
            {text === "" ? "Summarise" : "Write it again"}
          </Button>
        )}
      </div>
      {writing && <p className="shimmer-text text-sm">An agent is writing the summary</p>}
      {summary?.state === "failed" && (
        <InlineNotice title="The last summary didn't finish">{summary.error || "Whoever asked for it can see why."}</InlineNotice>
      )}
      {summary?.state === "cleared" && <p className="text-sm text-muted-foreground">The summary was removed, because somebody it was written from left themselves out.</p>}
      {summary?.may_remain && (
        <InlineNotice tone="warning" title="The call notes may still hold what they said">
          People had changed the summary in the meeting&apos;s call notes, so Nexul left it there. Check the notes and take their words out.
        </InlineNotice>
      )}
      {text !== "" && <DiscordMarkdown text={text} className="space-y-0.5 text-sm" />}
      {!summary && canSummarise && <p className="text-sm text-muted-foreground">Your agent, on your own computer, writes what was decided and who does what.</p>}
      {!summary && off && (
        <p className="text-sm text-muted-foreground">
          Summaries were off when these notes started, so this call gets none. For the next calls:{" "}
          <Link to={wsPath(agentPlayPath("doc", off.id))} className="underline underline-offset-4 hover:text-foreground">
            switch on {off.label}
          </Link>
        </p>
      )}
    </section>
  );
};
