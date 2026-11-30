import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { runOrder, ticketRuns } from "@/components/home/homeRuns";
import { HomeRowsSkeleton } from "@/components/home/HomeRowsSkeleton";
import { HomeRunRow } from "@/components/home/HomeRunRow";
import { HomeSection } from "@/components/home/HomeSection";
import { useFetchTicketRows } from "@/hooks/TicketRowHooks";
import { useFetchActiveTrails } from "@/hooks/TrailHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { boardPath, type Project } from "@/models/Project";

const SHOWN = 5;

export const HomeRunsSection = ({ project }: { project: Project }) => {
  const wsPath = useWorkspacePath();
  const targets = useFetchActiveTrails(project.id);
  const shown = targets.data ? runOrder(targets.data).slice(0, SHOWN) : [];
  const rows = useFetchTicketRows(project.id, shown);
  const error = targets.error ?? rows.error;
  const runs = targets.data && (shown.length === 0 || rows.data) ? ticketRuns(targets.data, shown, rows.data ?? []) : undefined;
  return (
    <HomeSection title="Plays running" more={{ to: wsPath(boardPath(project)), label: "Open board" }}>
      {!error && !runs && <HomeRowsSkeleton label="Loading plays" />}
      {error && <ErrorDisplay error={error} className="p-6" />}
      {runs && runs.length === 0 && <EmptyRow flush className="py-2">No plays are running on tickets in {project.name}.</EmptyRow>}
      {runs && runs.length > 0 && (
        <ul>
          {runs.map((run) => (
            <HomeRunRow key={run.ticket.id} run={run} prefix={project.prefix} />
          ))}
        </ul>
      )}
    </HomeSection>
  );
};
