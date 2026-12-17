import { InterviewChecklist } from "@/components/memory/InterviewChecklist";
import { InterviewMemorySection } from "@/components/memory/InterviewMemorySection";
import { InterviewRunHeader } from "@/components/memory/InterviewRunHeader";
import { InterviewSourcesSection } from "@/components/memory/InterviewSourcesSection";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PageHeader } from "@/components/PageHeader";
import { PageTabs, PageTabsContent } from "@/components/PageTabs";
import { HarnessReadinessNote } from "@/components/play/HarnessReadinessNote";
import { useFetchInterviewSources, useInterviewPlays } from "@/hooks/InterviewSourceHooks";
import { useFetchInterviewAnswers, useFetchMemoriesByProject, useFetchProjectInterviewTemplate } from "@/hooks/MemoryHooks";
import { useHarnessReadinessAnswered } from "@/hooks/PairingHooks";
import { useFetchTrails } from "@/hooks/TrailHooks";
import { useWorkspaceCrumb } from "@/hooks/useCrumbs";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { answered } from "@/lib/queryAnswered";
import { boardPath, type Project } from "@/models/Project";

interface ProjectInterviewProps {
  project: Project;
}

export const ProjectInterview = ({ project }: ProjectInterviewProps) => {
  const workspaceCrumb = useWorkspaceCrumb();
  const wsPath = useWorkspacePath();
  const { followUp, draft, audit, answered: playsAnswered } = useInterviewPlays(project.id);
  const runnable = !!(followUp || draft || audit);
  // One loader until the readiness note, the run header's facts and both question columns are in, so nothing lands above the tabs or between the columns.
  const pending = ![
    playsAnswered,
    useHarnessReadinessAnswered(project.id, runnable),
    answered(useFetchMemoriesByProject(project.id)),
    answered(useFetchInterviewAnswers(project.id)),
    answered(useFetchTrails("interview", project.id)),
    answered(useFetchProjectInterviewTemplate(project.id)),
    answered(useFetchInterviewSources(project.id)),
  ].every(Boolean);
  return (
  <div className="@container/interview max-w-[68rem] space-y-6">
    <PageHeader
      crumbs={[workspaceCrumb, { label: project.name, to: wsPath(boardPath(project)) }]}
      title="Interview"
      meta={
        <span className="max-w-[64ch]">
          Answer questions about how this project works. The agent asks about gaps, then writes the rules every agent turn here follows.
        </span>
      }
    />
    {pending && <LoadingDisplay />}
    {!pending && runnable && <HarnessReadinessNote projectId={project.id} className="text-sm" />}
    {!pending && <InterviewRunHeader project={project} />}
    {!pending && (
    <PageTabs
      label="Interview sections"
      tabs={[
        { value: "questions", label: "Questions" },
        { value: "memory", label: "Memory" },
      ]}
    >
      <PageTabsContent value="questions" className="@container">
        <div className="grid items-start gap-x-12 gap-y-10 @min-[60rem]:grid-cols-[minmax(0,1fr)_20rem] @min-[60rem]:gap-y-6">
          <InterviewChecklist projectId={project.id} />
          <InterviewSourcesSection projectId={project.id} />
        </div>
      </PageTabsContent>
      <PageTabsContent value="memory" className="@container">
        <InterviewMemorySection project={project} />
      </PageTabsContent>
    </PageTabs>
    )}
  </div>
  );
};
