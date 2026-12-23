import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { WaitingRepositoryRow } from "@/components/project/WaitingRepositoryRow";
import { ServicesFeed } from "@/components/service/ServicesFeed";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { BranchDeploymentRow } from "@/components/stack/BranchDeploymentRow";
import { AddServiceLink } from "@/components/wizard/AddServiceLink";
import { useFetchServices } from "@/hooks/ServiceHooks";
import { useFetchOrphanedCopies } from "@/hooks/StackHooks";
import { useWaitingRepos } from "@/hooks/useWaitingRepos";

interface ProjectServicesProps {
  projectId: string;
}

export const ProjectServices = ({ projectId }: ProjectServicesProps) => {
  const { data: services, isPending, error } = useFetchServices(projectId);
  const waiting = useWaitingRepos(projectId);
  const { data: orphaned } = useFetchOrphanedCopies(projectId);

  return (
    <SettingsCard
      id="services"
      title="Deployed"
      description="What this project deploys, each with its own deploys, logs, and hostnames."
      aside={
        <AddServiceLink projectId={projectId} variant="outline" size="sm">
          New service
        </AddServiceLink>
      }
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {services && services.length === 0 && !waiting?.length && (
        <EmptyRow>No services yet. Create one to set up its first deploy.</EmptyRow>
      )}
      {services && services.length > 0 && <ServicesFeed services={services} />}
      {services && waiting && waiting.length > 0 && (
        <section aria-label="Not deployed" className="not-first:mt-6">
          <Microheader className="flex h-8 items-center">Not deployed</Microheader>
          <ul className={settingsListClass}>
            {waiting.map((repo) => (
              <WaitingRepositoryRow key={repo.full_name} projectId={projectId} repo={repo} />
            ))}
          </ul>
        </section>
      )}
      {orphaned && orphaned.total > 0 && (
        <section aria-label="Copies without a stack" className="not-first:mt-6">
          <Microheader className="flex h-8 items-center">Copies without a stack</Microheader>
          <p className="pb-2 text-xs text-muted-foreground">
            The stack these branch copies came from is deleted, so no push updates them. They run until you tear them down.
            {orphaned.total > orphaned.items.length && ` Showing ${orphaned.items.length} of ${orphaned.total}.`}
          </p>
          <ul className={settingsListClass}>
            {orphaned.items.map((copy) => (
              <BranchDeploymentRow key={copy.id} deployment={copy} orphaned />
            ))}
          </ul>
        </section>
      )}
    </SettingsCard>
  );
};
