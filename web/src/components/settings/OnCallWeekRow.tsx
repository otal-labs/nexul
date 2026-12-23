import type { OnCallWeek } from "@nexul/client-core/onCall";

import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { useAnswerWeek, useOfferWeek, useWithdrawWeek } from "@/hooks/OnCallHooks";
import { formatDateParts } from "@/utils/TimeUtility";

// Turns change at 00:00 UTC, so a week is named by its UTC days wherever it is read.
const day = (iso: string) => formatDateParts(new Date(iso), { day: "numeric", month: "short", timeZone: "UTC" });

const note = (week: OnCallWeek, me: string): string => {
  const why = week.for ? `Taken over from ${week.for === me ? "you" : week.for}` : "";
  if (!week.asked) return why;
  const asked = week.asked === me ? `${week.login} asks you to take it` : `${week.asked} is asked to take it`;
  return [why, asked].filter(Boolean).join(". ");
};

interface OnCallWeekRowProps {
  projectId: string;
  week: OnCallWeek;
  me: string;
  others: string[];
}

export const OnCallWeekRow = ({ projectId, week, me, others }: OnCallWeekRowProps) => {
  const offer = useOfferWeek(projectId);
  const withdraw = useWithdrawWeek(projectId);
  const answer = useAnswerWeek(projectId);
  const mine = week.login === me;
  const dates = `${day(week.starts_at)} to ${day(week.ends_at)}`;
  const why = note(week, me);
  return (
    <li className="flex min-h-11 flex-wrap items-center justify-between gap-x-4 gap-y-2 py-2">
      <div className="min-w-0 text-sm">
        <p className="truncate">
          <span className="text-muted-foreground tabular-nums">{dates}</span> <span className="font-medium">{mine ? "You" : week.login}</span>
        </p>
        {why && <p className="text-xs text-pretty text-muted-foreground">{why}</p>}
      </div>
      {mine && !week.asked && others.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button size="sm" variant="outline" disabled={offer.isPending} aria-label={`Hand over ${dates}`}>
              Hand over
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {others.map((to) => (
              <DropdownMenuItem key={to} onSelect={() => offer.mutate({ week, to })}>
                Ask {to}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      {mine && !!week.asked && (
        <Button size="sm" variant="outline" disabled={withdraw.isPending} aria-label={`Withdraw the request for ${dates}`} onClick={() => withdraw.mutate(week)}>
          Withdraw
        </Button>
      )}
      {!!me && week.asked === me && (
        <div className="flex gap-2">
          <Button size="sm" variant="outline" disabled={answer.isPending} aria-label={`Say no to ${dates}`} onClick={() => answer.mutate({ week, accept: false })}>
            Say no
          </Button>
          <Button size="sm" disabled={answer.isPending} aria-label={`Take ${dates}`} onClick={() => answer.mutate({ week, accept: true })}>
            Take the week
          </Button>
        </div>
      )}
    </li>
  );
};
