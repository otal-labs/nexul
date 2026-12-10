import { CheckCircle2, ArchiveIcon, History, RotateCcw, TicketIcon } from "lucide-react";
import { Link } from "react-router";

import type { EntityAnswer } from "@nexul/client-core/actionState";

import { ActionButton } from "@/components/action/ActionButton";
import { NoFillBadge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useSetErrorGroupStatus } from "@/hooks/ErrorHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { ErrorGroupStatus, type ErrorDeploy, type ErrorGroup } from "@/models/ErrorGroup";
import { formatAge, formatRelativeTime } from "@/utils/TimeUtility";

interface ErrorGroupRowProps {
  group: ErrorGroup;
  projectId: string | undefined;
  answer: EntityAnswer | undefined;
}

// The one move a row offers: an open group resolves, anything filed away reopens; archiving sits beside an open one.
const StatusActions = ({ group, projectId, answer }: ErrorGroupRowProps) => {
  const setStatus = useSetErrorGroupStatus();
  const gate = { permission: "stacks:write" as const, projectId, answer, verb: "change this stack's errors" };
  const move = (status: ErrorGroupStatus) => setStatus.mutate({ id: group.id, status });
  return (
    <span className="flex items-center gap-1">
      {group.status === ErrorGroupStatus.Open && (
        <ActionButton {...gate} variant="ghost" size="sm" icon={CheckCircle2} disabled={setStatus.isPending} onClick={() => move(ErrorGroupStatus.Resolved)}>
          Resolve
        </ActionButton>
      )}
      {group.status === ErrorGroupStatus.Open && (
        <ActionButton {...gate} variant="ghost" size="icon" icon={ArchiveIcon} aria-label={`Archive ${group.title}`} title="Archive" className="size-7 text-muted-foreground" disabled={setStatus.isPending} onClick={() => move(ErrorGroupStatus.Archived)} />
      )}
      {group.status !== ErrorGroupStatus.Open && (
        <ActionButton {...gate} variant="ghost" size="sm" icon={RotateCcw} disabled={setStatus.isPending} onClick={() => move(ErrorGroupStatus.Open)}>
          Reopen
        </ActionButton>
      )}
    </span>
  );
};

const commitOf = (d: ErrorDeploy) => d.commit?.slice(0, 7) ?? d.id.slice(-7);

// One group per line: what was raised and where, how often and how lately, its ticket, and what to do with it.
export const ErrorGroupRow = ({ group, projectId, answer }: ErrorGroupRowProps) => {
  const wsPath = useWorkspacePath();
  const release = [group.latest.release, group.latest.environment].filter(Boolean).join(" · ");
  return (
    <li className="py-2.5">
      <div className="grid grid-cols-[minmax(0,1fr)_9.5rem] items-center gap-x-4 @3xl:grid-cols-[minmax(0,1fr)_4.5rem_4rem_9.5rem]">
        <div className="min-w-0 space-y-0.5">
          <p className="flex min-w-0 items-center gap-2">
            <span className="min-w-0 truncate text-sm font-medium text-foreground" title={group.title}>
              {group.title}
            </span>
            {group.status === ErrorGroupStatus.Resolved && <NoFillBadge icon={CheckCircle2} color="text-success" className="shrink-0">resolved</NoFillBadge>}
            {group.status === ErrorGroupStatus.Archived && <NoFillBadge icon={ArchiveIcon} color="text-muted-foreground" className="shrink-0">archived</NoFillBadge>}
            {group.status === ErrorGroupStatus.Open && group.regressed_in && (
              <NoFillBadge icon={History} color="text-warning" className="shrink-0" title={`Came back after it was resolved, under deploy ${group.regressed_in.id}: its commit is the suspect`}>
                {`regressed in ${commitOf(group.regressed_in)}`}
              </NoFillBadge>
            )}
          </p>
          <p className="flex min-w-0 gap-2 font-mono text-xs text-muted-foreground">
            {group.culprit && <span className="min-w-0 truncate">{group.culprit}</span>}
            {release && <span className="hidden shrink-0 @xl:inline">{release}</span>}
            {group.first_deploy && <span className="shrink-0" title={`First seen under deploy ${group.first_deploy.id}`}>{`since ${commitOf(group.first_deploy)}`}</span>}
            {/* Narrow, the count and age columns fold into this line. */}
            <span className="shrink-0 tabular-nums @3xl:hidden">{`${group.count.toLocaleString()}× · ${formatAge(group.last_seen)}`}</span>
          </p>
        </div>
        <span className="hidden text-right font-mono text-sm tabular-nums @3xl:block" title={`${group.count.toLocaleString()} events`}>
          {group.count.toLocaleString()}
        </span>
        <span className="hidden text-right font-mono text-xs text-muted-foreground @3xl:block" title={`Last seen ${formatRelativeTime(group.last_seen)}, first ${formatRelativeTime(group.first_seen)}`}>
          {formatAge(group.last_seen)}
        </span>
        <span className="flex items-center justify-end gap-1">
          {group.ticket_id && (
            <Button asChild variant="ghost" size="icon" className="size-7 text-muted-foreground">
              <Link to={wsPath(`/tickets/${group.ticket_id}`)} aria-label={`Ticket of ${group.title}`} title="Ticket">
                <TicketIcon aria-hidden />
              </Link>
            </Button>
          )}
          <StatusActions group={group} projectId={projectId} answer={answer} />
        </span>
      </div>
    </li>
  );
};
