import { PaneHeader } from "@/components/computers/PaneHeader";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useFetchLiveSessions } from "@/hooks/LiveSessionHooks";
import { SESSION_STATE, type ComputerSessions, type LiveSession, type TeamSession } from "@/models/LiveSession";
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
    <div className="flex min-w-0 flex-wrap items-baseline gap-x-3">
      <h4 className="min-w-0 font-mono text-sm font-medium break-words">{computer.name}</h4>
      <span className="text-xs text-muted-foreground">{computer.shown ? "Shown to your team" : "Only you see these"}</span>
    </div>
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

interface TeamSectionProps {
  sessions: TeamSession[];
  unread: boolean;
}

const TeamSection = ({ sessions, unread }: TeamSectionProps) => (
  <section aria-label="Your team" className="space-y-2">
    <h4 className="text-sm font-medium">Your team</h4>
    {unread && <p className="text-xs text-muted-foreground">Couldn't load your team's sessions</p>}
    {!unread && sessions.length === 0 && <p className="text-xs text-muted-foreground">Nobody shows a session you can see</p>}
    {sessions.length > 0 && (
      <ul className="divide-y divide-border rounded-lg border border-border">
        {sessions.map((session, i) => (
          <li key={`${session.person}/${session.computer}/${session.title}/${i}`} className="flex min-w-0 items-start gap-4 px-4 py-3">
            <div className="min-w-0 flex-1 space-y-0.5">
              <p dir="auto" className="text-sm break-words text-foreground">
                {session.title || "Untitled"}
              </p>
              <p className="flex min-w-0 flex-wrap gap-x-2 text-xs text-muted-foreground">
                <span className="min-w-0 break-words text-foreground">{session.person}</span>
                <span className="min-w-0 font-mono break-all">{session.computer}</span>
                <span className="min-w-0 break-words">{session.projects.join(", ")}</span>
              </p>
            </div>
            <SettingsStatus tone={SESSION_STATE[session.state].tone} className="shrink-0">
              {session.state === "waiting" ? "Waiting for them" : SESSION_STATE[session.state].text}
            </SettingsStatus>
          </li>
        ))}
      </ul>
    )}
  </section>
);

// The agent sessions going on now on each of your computers, then those teammates show you; read only.
export const LiveSessionsPane = () => {
  const { data, error, isPending } = useFetchLiveSessions();
  const computers = data?.computers;
  const team = data?.team ?? [];

  return (
    <div className="space-y-6">
      <PaneHeader title="Live sessions" />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} title="Couldn't load your sessions." />}
      {computers?.length === 0 && team.length === 0 && <NoDataDisplay message="Add a computer to see its sessions" />}
      {computers && (
        <div className="max-w-2xl space-y-6">
          {computers.map((computer) => (
            <ComputerSessionsSection key={computer.computer_id} computer={computer} />
          ))}
          <TeamSection sessions={team} unread={data.team_unread ?? false} />
        </div>
      )}
    </div>
  );
};
