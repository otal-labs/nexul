import { ArchiveIcon, PackageIcon } from "lucide-react";
import { useState } from "react";

import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ListPaneEmpty, ListPaneNoMatch } from "@/components/listpane/ListPaneEmpty";
import { ListPaneHeader } from "@/components/listpane/ListPaneHeader";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ReleaseListRow } from "@/components/release/ReleaseListRow";
import { Button } from "@/components/ui/button";
import { useFetchReleases } from "@/hooks/ReleaseHooks";
import { useReleaseDialog } from "@/hooks/useReleaseDialog";
import { cn } from "@/lib/utils";
import { projectToken, type Project } from "@/models/Project";

interface ReleasesListPaneProps {
  project: Project;
  selectedId: string | undefined;
}

// The project's releases, newest first; the archive button swaps in the archived ones.
export const ReleasesListPane = ({ project, selectedId }: ReleasesListPaneProps) => {
  const [search, setSearch] = useState("");
  const [archived, setArchived] = useState(false);
  const { data, error, isPending } = useFetchReleases(project.id, archived);
  const openRelease = useReleaseDialog(project.id);
  const query = search.trim().toLowerCase();
  const shown = data?.items.filter((r) => r.name.toLowerCase().includes(query));

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ListPaneHeader
        title={archived ? "Archived releases" : "Releases"}
        count={data?.total ?? 0}
        newLabel="New release"
        newPermission="tickets:write"
        newVerb="add releases"
        projectId={project.id}
        onNew={() => void openRelease()}
        search={search}
        onSearch={setSearch}
        controls={
          <Button
            variant="ghost"
            size="icon"
            className={cn("size-8", archived && "bg-accent text-foreground")}
            aria-label="Show archived releases"
            aria-pressed={archived}
            onClick={() => setArchived(!archived)}
          >
            <ArchiveIcon />
          </Button>
        }
      />
      <div className="scroll-edge min-h-0 flex-1 overflow-y-auto pb-6 [scrollbar-gutter:stable_both-edges]">
        {isPending && <LoadingDisplay label="Loading releases…" />}
        {error && <ErrorDisplay error={error} title="Couldn't load releases." />}
        {data && data.items.length === 0 && (
          <ListPaneEmpty icon={PackageIcon} message={archived ? "No archived releases" : "No releases yet"} />
        )}
        {data && data.items.length > 0 && shown?.length === 0 && <ListPaneNoMatch onClear={() => setSearch("")} />}
        {shown && shown.length > 0 && (
          <EnterList>
            {shown.map((release) => (
              <ReleaseListRow key={release.id} release={release} projectToken={projectToken(project)} selected={release.id === selectedId} />
            ))}
          </EnterList>
        )}
      </div>
    </div>
  );
};
