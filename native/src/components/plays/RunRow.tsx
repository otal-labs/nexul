import { memo } from "react";

import { trailSummary } from "@nexul/client-core/trail";

import { RunMark } from "@/components/plays/RunMark";
import { RelativeTime } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { Text } from "@/components/ui/text";
import type { Trail } from "@/models/Trail";

interface RunRowProps<Run extends Trail> {
  run: Run;
  // What the row names first: the play on a ticket's list, the ticket or doc on a list across targets.
  title: string;
  // What the title leaves out and the list doesn't say: the play, or the ticket's key.
  context?: string | undefined;
  inset?: boolean;
  // One function for the whole list, so a frame for another run leaves this row alone.
  onOpen: (run: Run) => void;
}

const RunRowView = <Run extends Trail>({ run, title, context, inset = true, onOpen }: RunRowProps<Run>) => {
  const summary = trailSummary(run.state, run.last_error, run.activity.at(-1), run.question);
  return (
    <Row
      inset={inset}
      aria-label={[title, context, summary].filter(Boolean).join(", ")}
      leading={<RunMark state={run.state} question={run.question} />}
      title={title}
      sub={[context, summary].filter(Boolean).join(" · ")}
      trailing={
        <Text className="text-row tabular-nums text-muted-foreground">
          <RelativeTime iso={run.started_at} />
        </Text>
      }
      onPress={() => onOpen(run)}
    />
  );
};

// How the run stands, what it ran on, its newest step or how it ended, and when it started.
export const RunRow = memo(RunRowView) as typeof RunRowView;
