import { ChevronLeftIcon } from "lucide-react";
import { useState, type MouseEvent } from "react";

import { Button } from "@/components/ui/button";
import { ComputerPane } from "@/components/computers/ComputerPane";
import { ComputersList } from "@/components/computers/ComputersList";
import { LiveSessionsPane } from "@/components/computers/LiveSessionsPane";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PaneHeader } from "@/components/computers/PaneHeader";
import { HarnessReadinessLine } from "@/components/settings/HarnessReadinessLine";
import { PairingDefaultsForm } from "@/components/settings/PairingDefaultsForm";
import { ProjectLinkForm } from "@/components/settings/ProjectLinkForm";
import { useListOrderComputers, useFetchPairingDefaults } from "@/hooks/PairingHooks";
import { useFlash } from "@/hooks/useFlash";
import { useFetchProjectLinks, useProjectLinkSummary } from "@/hooks/PairingProjectHooks";
import { useFetchWorkspaceProjects } from "@/hooks/ProjectHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { DEFAULTS_ID, PROJECT_TARGET_PREFIX, SESSIONS_ID } from "@/models/Agent";
import { cn } from "@/lib/utils";

interface ProjectRunPaneProps {
  projectId: string;
}

// Waits for the links too, so the form never seeds "Uses your defaults" before the project's own link has loaded.
const ProjectRunPane = ({ projectId }: ProjectRunPaneProps) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: projects, error: projectsError, isPending: projectsPending } = useFetchWorkspaceProjects(workspaceId);
  const { data: links, error: linksError, isPending: linksPending } = useFetchProjectLinks();
  const project = projects?.find((p) => p.id === projectId);
  const link = links?.find((l) => l.project_id === projectId);
  const summary = useProjectLinkSummary(link);
  const [saved, flash] = useFlash();
  const error = projectsError || linksError;

  return (
    <div className="space-y-6">
      {(projectsPending || linksPending) && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {projects && links && !project && <NoDataDisplay message="That project isn't here" />}
      {project && links && <PaneHeader title={project.name} meta={summary} note={saved ? "Saved" : "Changes save as you go"} />}
      {project && links && (
        <div className="@container max-w-2xl">
          <ProjectLinkForm projectId={project.id} projectName={project.name} link={link ?? { project_id: project.id, computers: [], checkouts: [] }} onSaved={flash} />
        </div>
      )}
    </div>
  );
};

// What @Agent and every project's runs use until a project changes it, and where a chat outside a project starts now.
const DefaultsRunPane = () => {
  const { data: defaults, error, isPending } = useFetchPairingDefaults();
  const [saved, flash] = useFlash();

  return (
    <div className="space-y-6">
      <PaneHeader title="Defaults" meta={<HarnessReadinessLine />} note={saved ? "Saved" : "Changes save as you go"} />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {defaults && (
        <div className="@container max-w-2xl">
          <PairingDefaultsForm defaults={defaults} onSaved={flash} />
        </div>
      )}
    </div>
  );
};

// With only the list on screen no row is "open", so the current fill and edge wait until a record is.
const SINGLE_PANE_PLAIN =
  "max-[919px]:[&_li:has(a[aria-current=page])]:bg-transparent! max-[919px]:[&_li:has(a[aria-current=page])>span[aria-hidden]]:hidden";

interface ComputersBodyProps {
  // The `computers` param: "" the first computer, a computer's id, "sessions", "defaults", or "project:<id>".
  target: string;
}

// The list beside the open record; each column scrolls on its own. Below 920px one of them shows at a time: the list when
// the dialog opens on no record, then the record with a back control.
export const ComputersBody = ({ target }: ComputersBodyProps) => {
  const { data: computers } = useListOrderComputers();
  // The target the list was last asked for; picking a row sends the person to the record, whatever it is.
  const [listFor, setListFor] = useState<string | null>(target === "" ? "" : null);
  const listShown = listFor === target;
  const current = target === "" ? (computers?.[0]?.id ?? "") : target;
  const isProject = current.startsWith(PROJECT_TARGET_PREFIX);
  const isComputer = current !== "" && current !== DEFAULTS_ID && current !== SESSIONS_ID && !isProject;

  const onListClick = (e: MouseEvent) => {
    if ((e.target as HTMLElement).closest("a")) setListFor(null);
  };

  return (
    <div className="grid min-h-0 flex-1 grid-cols-1 grid-rows-[minmax(0,1fr)] min-[920px]:grid-cols-[18rem_minmax(0,1fr)] xl:grid-cols-[26rem_minmax(0,1fr)]">
      {/* A scroller of its own: the app's scrollbar and edge fade, and room under its last row so the fade clears at the end. */}
      <nav
        aria-label="Computers and run settings"
        tabIndex={-1}
        onClick={onListClick}
        data-state={listShown ? "active" : "inactive"}
        className={cn("scroll-edge quiet-focus min-h-0 overflow-y-auto border-border pb-6 outline-none [scrollbar-gutter:stable] max-[919px]:data-[state=inactive]:hidden min-[920px]:border-r", listShown && SINGLE_PANE_PLAIN)}
      >
        <ComputersList current={current} />
      </nav>
      <section aria-label="Details" data-state={listShown ? "inactive" : "active"} className="scroll-edge min-h-0 overflow-y-auto px-4 pt-4 pb-6 [scrollbar-gutter:stable] max-[919px]:data-[state=inactive]:hidden sm:px-6 sm:pt-6">
        <Button type="button" variant="ghost" size="sm" className="-ml-2 mb-3 min-[920px]:hidden" onClick={() => setListFor(target)}>
          <ChevronLeftIcon aria-hidden />
          Computers
        </Button>
        <div className="space-y-6">
          {isComputer && <ComputerPane key={current} computerId={current} />}
          {current === SESSIONS_ID && <LiveSessionsPane />}
          {current === DEFAULTS_ID && <DefaultsRunPane />}
          {isProject && <ProjectRunPane key={current} projectId={current.slice(PROJECT_TARGET_PREFIX.length)} />}
          {computers && computers.length === 0 && current === "" && <NoDataDisplay message="No computers yet. Add one to run plays on it." />}
        </div>
      </section>
    </div>
  );
};
