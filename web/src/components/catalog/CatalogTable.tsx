import { Link } from "react-router";

import { OverflowCount } from "@/components/OverflowCount";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import { SCORECARD_RULE_LABEL, type CatalogEntry, type CatalogHealth } from "@/models/Catalog";
import { formatRelativeTime } from "@/utils/TimeUtility";

const healthDot: Record<CatalogHealth, string> = { ok: "bg-success", degraded: "bg-warning-mark", down: "bg-destructive" };
const healthLabel: Record<CatalogHealth, string> = { ok: "Up", degraded: "Degraded", down: "Down" };

const cell = "px-3 py-2.5 align-top";
const head = "px-3 pb-2 text-left text-xs font-medium text-muted-foreground";

interface CatalogTableProps {
  entries: CatalogEntry[];
  projectNames: Map<string, string>;
}

// Ruled rows, not boxes: one stack a row, its score last so the eye runs down one column to find the gaps.
export const CatalogTable = ({ entries, projectNames }: CatalogTableProps) => {
  const wsPath = useWorkspacePath();
  return (
    <table className="w-full border-collapse text-sm">
      <thead>
        <tr className="border-b border-border">
          <th className={head}>Stack</th>
          <th className={head}>Owner</th>
          <th className={cn(head, "hidden lg:table-cell")}>Repository</th>
          <th className={head}>Last deploy</th>
          <th className={head}>Health</th>
          <th className={cn(head, "text-right")}>Tickets</th>
          <th className={cn(head, "hidden text-right lg:table-cell")}>Runbooks</th>
          <th className={cn(head, "text-right")}>Score</th>
        </tr>
      </thead>
      <tbody>
        {entries.map((entry) => {
          const card = entry.scorecard;
          const repo = entry.build_source?.repo_name ? `${entry.build_source.repo_owner}/${entry.build_source.repo_name}` : "";
          return (
            <tr key={entry.id} className="border-b border-border last:border-b-0 hover:bg-muted/40">
              <td className={cell}>
                <Link to={wsPath(`/stacks/${entry.id}`)} className="font-medium hover:underline">
                  {entry.name}
                </Link>
                <div className="text-xs text-muted-foreground">{projectNames.get(entry.project_id ?? "") ?? entry.machine}</div>
              </td>
              <td className={cn(cell, !entry.owner && "text-muted-foreground")}>{entry.owner || "—"}</td>
              <td className={cn(cell, "hidden font-mono text-xs lg:table-cell", !repo && "text-muted-foreground")}>{repo || "—"}</td>
              <td className={cn(cell, !entry.last_deploy && "text-muted-foreground")}>
                {entry.last_deploy ? (
                  <>
                    {formatRelativeTime(entry.last_deploy.at)}
                    <div className="text-xs text-muted-foreground">{entry.last_deploy.status}</div>
                  </>
                ) : (
                  "Never"
                )}
              </td>
              <td className={cell}>
                <span className="inline-flex items-center gap-1.5">
                  <span aria-hidden className={cn("size-2 rounded-full", healthDot[entry.health])} />
                  {healthLabel[entry.health]}
                </span>
              </td>
              <td className={cn(cell, "text-right tabular-nums", entry.open_tickets === 0 && "text-muted-foreground")}>{entry.open_tickets}</td>
              <td className={cn(cell, "hidden text-right tabular-nums lg:table-cell", entry.runbooks === 0 && "text-muted-foreground")}>
                {entry.runbooks}
              </td>
              <td className={cn(cell, "text-right")}>
                {card.failing.length === 0 && <span className="font-mono tabular-nums text-success">{card.score}/{card.total}</span>}
                {card.failing.length > 0 && (
                  <OverflowCount label={`Missing ${card.failing.length} of ${card.total} rules`} items={card.failing.map((r) => SCORECARD_RULE_LABEL[r])}>
                    {card.score}/{card.total}
                  </OverflowCount>
                )}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
};
