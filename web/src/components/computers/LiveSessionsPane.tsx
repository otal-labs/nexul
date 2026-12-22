import { PaneHeader } from "@/components/computers/PaneHeader";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useFetchLiveSessions } from "@/hooks/LiveSessionHooks";
import { SESSION_STATE, type ComputerSessions, type LiveSession } from "@/models/LiveSession";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface SessionRowProps {
  session: LiveSession;
}

const SessionRow = ({ session }: SessionRowProps) => {
  const state = SESSION_STATE[session.state];
  return (
    <li className="flex min-w-0 items-start gap-4 px-4 py-3">
      <div className="min-w-0 flex-1 space-y-0.5">
        <p dir="auto" className="text-sm break-words text-foreground">
          {session.title || "Untitled"}
        </p>
        <p className="flex min-w-0 flex-wrap gap-x-2 text-xs text-muted-foreground">
          {session.project && <span className="min-w-0 break-words">{session.project}</span>}
          {session.branch && <span className="min-w-0 font-mono break-all">{session.branch}</span>}
        </p>
      </div>
      <div className="flex shrink-0 flex-col items-end gap-0.5">
        <SettingsStatus tone={state.tone}>{state.text}</SettingsStatus>
        {session.since && (
          <span title="Started" className="font-mono text-xs text-muted-foreground tabular-nums">
            {formatRelativeTime(session.since)}
          </span>
        )}
      </div>
    </li>
  );
};

interface ComputerSessionsSectionProps {
  computer: ComputerSessions;
}

const ComputerSessionsSection = ({ computer }: ComputerSessionsSectionProps) => (
  <section aria-label={computer.name} className="space-y-2">
    <h4 className="font-mono text-sm font-medium break-words">{computer.name}</h4>
    {computer.unread && <p className="text-xs text-muted-foreground">{computer.unread}</p>}
    {!computer.unread && computer.sessions.length === 0 && <p className="text-xs text-muted-foreground">Nothing going on</p>}
    {computer.sessions.length > 0 && (
      <ul className="divide-y divide-border rounded-lg border border-border">
        {computer.sessions.map((session) => (
          <SessionRow key={session.id} session={session} />
        ))}
      </ul>
    )}
  </section>
);

// The agent sessions going on now on each of your computers, read only; only their owner ever receives them.
export const LiveSessionsPane = () => {
  const { data: computers, error, isPending } = useFetchLiveSessions();

  return (
    <div className="space-y-6">
      <PaneHeader title="Live sessions" meta="Only you see these" />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} title="Couldn't load your sessions." />}
      {computers?.length === 0 && <NoDataDisplay message="Add a computer to see its sessions" />}
      {computers && computers.length > 0 && (
        <div className="max-w-2xl space-y-6">
          {computers.map((computer) => (
            <ComputerSessionsSection key={computer.computer_id} computer={computer} />
          ))}
        </div>
      )}
    </div>
  );
};
