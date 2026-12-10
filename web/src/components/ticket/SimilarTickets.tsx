import { microheaderClass } from "@/components/Microheader";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useSimilarTickets } from "@/hooks/TicketMergeHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";

interface SimilarTicketsProps {
  projectId: string | undefined;
  title: string;
}

// Likely duplicates of a new ticket's title, open or closed, from the project's search index; each opens in a new tab
// so the draft stays (ADR 0265). A plain link: the dialog renders outside the router.
export const SimilarTickets = ({ projectId, title }: SimilarTicketsProps) => {
  const { data: similar } = useSimilarTickets(projectId, title);
  const { data: projects } = useFetchProjects();
  const wsPath = useWorkspacePath();
  const prefix = projects?.find((p) => p.id === projectId)?.prefix;
  if (!similar?.length || title.trim().length < 3 || !prefix) return null;

  return (
    <section aria-label="Similar tickets" className="space-y-0.5">
      <h3 className={microheaderClass}>Similar tickets</h3>
      <ul className="flex flex-col">
        {similar.map((t) => (
          <li key={t.id}>
            <a
              href={wsPath(`/tickets/${prefix}-${t.number}`)}
              target="_blank"
              rel="noopener"
              className="flex min-w-0 items-baseline gap-2 rounded-md px-2 py-1 text-xs underline-offset-4 transition-colors duration-150 ease-standard hover:bg-accent hover:underline"
            >
              <span className="shrink-0 font-mono">{`${prefix}-${t.number}`}</span>
              <span dir="auto" className="min-w-0 truncate text-muted-foreground">
                {t.title}
              </span>
            </a>
          </li>
        ))}
      </ul>
    </section>
  );
};
