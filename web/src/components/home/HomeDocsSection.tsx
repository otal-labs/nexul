import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { DocRecentRow } from "@/components/doc/DocRecentRow";
import { HomeMoreLink } from "@/components/home/HomeMoreLink";
import { HomeRowsSkeleton } from "@/components/home/HomeRowsSkeleton";
import { HomeSection } from "@/components/home/HomeSection";
import { useFetchDocsByProject } from "@/hooks/DocHooks";
import { useDocFolderNames } from "@/hooks/DocFolderHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { projectToken, type Project } from "@/models/Project";

const SHOWN = 6;

// The Docs page's own recent rows from the list the sidebar's project already loads, newest edit first.
export const HomeDocsSection = ({ project }: { project: Project }) => {
  const wsPath = useWorkspacePath();
  const folderName = useDocFolderNames(project.id);
  const { data: docs, error, isPending } = useFetchDocsByProject(project.id);
  const live = docs?.filter((doc) => doc.can_open && !doc.archived).sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at));
  return (
    <HomeSection title="Recently edited docs" more={{ to: wsPath("/docs"), label: "Open docs" }}>
      {isPending && <HomeRowsSkeleton label="Loading docs" mark={false} />}
      {error && <ErrorDisplay error={error} className="p-6" />}
      {live && live.length === 0 && <EmptyRow flush className="py-2">No docs to open in {project.name} yet.</EmptyRow>}
      {live && live.length > 0 && (
        <ul>
          {live.slice(0, SHOWN).map((doc) => (
            <DocRecentRow key={doc.id} doc={doc} projectToken={projectToken(project)} folderName={folderName(doc.folder_id)} />
          ))}
        </ul>
      )}
      {live && live.length > SHOWN && <HomeMoreLink to={wsPath("/docs")} count={live.length - SHOWN} label="more in docs" />}
    </HomeSection>
  );
};
