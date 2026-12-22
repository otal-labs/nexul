import { useEffect } from "react";
import { ArchiveIcon, FileTextIcon, PlusIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { DocDragContext } from "@/components/doc/DocDragContext";
import { DocFolderSection } from "@/components/doc/DocFolderSection";
import { DocGroupSection } from "@/components/doc/DocGroupSection";
import { groupDocs } from "@/components/doc/docGroups";
import { DocListMenu } from "@/components/doc/DocListMenu";
import { DocTrashLink } from "@/components/doc/DocTrashLink";
import { formatShortAgo } from "@/components/doc/docTime";
import { docMatches, overviewLists } from "@/components/doc/docsOverviewLists";
import { NewDocFolderButton } from "@/components/doc/NewDocFolderButton";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ListPaneEmpty, ListPaneNoMatch } from "@/components/listpane/ListPaneEmpty";
import { ListPaneHeader } from "@/components/listpane/ListPaneHeader";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { useFetchDocFolders } from "@/hooks/DocFolderHooks";
import { useDocRunStates } from "@/hooks/TrailHooks";
import { useDocPins } from "@/hooks/useDocPins";
import { useDocRowMenus } from "@/hooks/useDocRowActions";
import { useNewDoc } from "@/hooks/useNewDoc";
import { useDocArchiveStore } from "@/stores/docArchiveStore";
import { useDocFolderStore } from "@/stores/docFolderStore";
import { useDocSortStore } from "@/stores/docSortStore";
import type { DocListItem } from "@/models/Doc";
import { projectToken, type Project } from "@/models/Project";
import { folderChain } from "@/utils/DocFolderTreeUtility";

interface DocsListPaneProps {
  docs: DocListItem[];
  project: Project;
  selectedId: string | undefined;
  /** The search shared with the overview beside the list. */
  search: string;
  onSearch: (value: string) => void;
}

const NONE: string[] = [];

// A search lists the folders with a match; the archived view lists the folders holding something, so empty ones don't pile up.
const folderFilter = (query: string, showArchived: boolean) => {
  if (query !== "") return docMatches(query);
  if (showArchived) return () => true;
  return undefined;
};

// Lists only the docs the viewer can open, by folder; the server still names the others, with can_open false.
export const DocsListPane = ({ docs, project, selectedId, search, onSearch }: DocsListPaneProps) => {
  const sortBy = useDocSortStore((s) => s.sortBy);
  const order = useDocSortStore((s) => s.order[project.id] ?? NONE);
  const showArchived = useDocArchiveStore((s) => s.showArchived);
  const { pinnedIds } = useDocPins();
  const newDoc = useNewDoc(project);
  const menuOf = useDocRowMenus(project.id);
  const { data: folders, error, isPending } = useFetchDocFolders(project.id);
  const openable = docs.filter((doc) => doc.can_open && doc.archived === showArchived);
  const query = search.trim().toLowerCase();
  const searching = query !== "";
  // A folder someone made shows before any doc does; only a project with just its default folder reads as empty.
  const bare = openable.length === 0 && (folders?.length ?? 0) < 2;
  const groups = folders && groupDocs({ docs: openable, folders, sortBy, order, pinnedIds, match: folderFilter(query, showArchived) });
  const token = projectToken(project);
  // Below 1024 the list is the whole page, so the docs a play holds lead it, wherever their folder is.
  const states = useDocRunStates(project.id, openable.map((doc) => doc.id));
  const shared = {
    menuOf,
    runStates: new Map(openable.map((doc, i) => [doc.id, states[i]])),
    agoOf: (doc: DocListItem) => formatShortAgo(sortBy === "created_at" ? doc.created_at : doc.updated_at),
  };
  const attention = overviewLists(openable, states).attention.map((item) => item.doc);
  const expandFolder = useDocFolderStore((s) => s.expand);
  const selectedFolderIds = folderChain(folders ?? [], docs.find((doc) => doc.id === selectedId)?.folder_id ?? "")
    .map((f) => f.id)
    .join(",");

  // Opening a doc shows where it lives, every folder on the way open; collapsing one afterwards still sticks.
  useEffect(() => {
    for (const id of selectedFolderIds.split(",").filter(Boolean)) expandFolder(project.id, id);
  }, [selectedId, selectedFolderIds, project.id, expandFolder]);

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ListPaneHeader
        title="Docs"
        count={openable.length}
        newLabel="New doc"
        newPermission="docs:write"
        newVerb="create docs"
        projectId={project.id}
        onNew={() => void newDoc()}
        {...(!selectedId && { newClassName: "lg:hidden" })}
        search={search}
        {...(docs.some((doc) => doc.can_open) && { onSearch })}
        controls={
          <>
            <DocListMenu projectId={project.id} />
            <NewDocFolderButton projectId={project.id} />
          </>
        }
      />
      <DocDragContext projectId={project.id}>
        <div className="scroll-edge min-h-0 flex-1 overflow-y-auto pb-6 [scrollbar-gutter:stable_both-edges]">
          {isPending && <LoadingDisplay />}
          {error && <ErrorDisplay error={error} title="Couldn't load folders." />}
          {groups && bare && !searching && !showArchived && (
            // From 1024 the overview beside the list says this, with its action.
            <div className="flex h-full items-center justify-center lg:hidden">
              <EmptyState
                icon={FileTextIcon}
                title="No docs yet"
                className="border-0"
                message="Specs, runbooks and meeting notes live here."
                action={
                  <ActionButton permission="docs:write" verb="create docs" projectId={project.id} size="sm" icon={PlusIcon} onClick={() => void newDoc()}>
                    New doc
                  </ActionButton>
                }
              />
            </div>
          )}
          {groups && groups.folders.length === 0 && groups.pinned.length === 0 && !searching && showArchived && <ListPaneEmpty icon={ArchiveIcon} message="No archived docs" />}
          {groups && groups.folders.length === 0 && groups.pinned.length === 0 && searching && <ListPaneNoMatch onClear={() => onSearch("")} />}
          {groups && attention.length > 0 && !searching && (
            <div className="lg:hidden">
              <DocGroupSection group={{ label: "Needs attention", docs: attention }} projectToken={token} selectedId={selectedId} shared={shared} />
            </div>
          )}
          {groups && groups.pinned.length > 0 && (
            <div className="pb-2">
              <DocGroupSection group={{ label: "Pinned", docs: groups.pinned }} projectToken={token} selectedId={selectedId} shared={shared} />
            </div>
          )}
          {groups && (!bare || searching || showArchived) && groups.folders.map((group) => (
            <DocFolderSection key={group.folder.id} group={group} projectToken={token} selectedId={selectedId} shared={shared} forceOpen={searching} sortable={sortBy === "manual" && !searching} />
          ))}
        </div>
      </DocDragContext>
      <DocTrashLink projectId={project.id} />
    </div>
  );
};
