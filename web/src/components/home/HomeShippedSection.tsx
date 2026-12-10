import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HomeRowsSkeleton } from "@/components/home/HomeRowsSkeleton";
import { HomeSection } from "@/components/home/HomeSection";
import { ShippedList } from "@/components/shipped/ShippedList";
import { useFetchShipped } from "@/hooks/ShippedHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { boardPath, type Project } from "@/models/Project";

// The last seven days of the sidebar project: tickets finished or moved to done, and deploys that ended.
export const HomeShippedSection = ({ project }: { project: Project }) => {
  const wsPath = useWorkspacePath();
  const { data: shipped, error, isPending } = useFetchShipped(project.id);
  const empty = shipped && shipped.tickets.length + shipped.deploys.length === 0;
  return (
    <HomeSection title="Shipped this week" more={{ to: wsPath(boardPath(project)), label: "Open board" }}>
      {isPending && <HomeRowsSkeleton label="Loading what shipped" />}
      {error && <ErrorDisplay error={error} className="p-6" />}
      {empty && <EmptyRow flush className="py-2">Nothing shipped in {project.name} in the last seven days.</EmptyRow>}
      {shipped && !empty && <ShippedList shipped={shipped} />}
    </HomeSection>
  );
};
