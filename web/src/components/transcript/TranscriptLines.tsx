import type { TranscriptLine } from "@/models/CallNotes";
import { formatClockTime } from "@/utils/TimeUtility";

// A name shows once per turn; the time stays on every line, so a quote can be found again.
export const TranscriptLines = ({ lines }: { lines: TranscriptLine[] }) => (
  <ol className="max-w-3xl space-y-1">
    {lines.map((line, i) => {
      const turn = lines[i - 1]?.user_id !== line.user_id;
      return (
        <li key={line.id} className="grid grid-cols-[3.5rem_1fr] gap-x-3 text-sm">
          {turn && i > 0 && <span aria-hidden className="col-span-2 h-3" />}
          {turn && <span className="col-start-2 font-medium">{line.name}</span>}
          <time dateTime={line.spoken_at} className="col-start-1 font-mono text-xs leading-5 text-muted-foreground tabular-nums">
            {formatClockTime(line.spoken_at)}
          </time>
          <p dir="auto" className="break-words">
            {line.text}
          </p>
        </li>
      );
    })}
  </ol>
);
