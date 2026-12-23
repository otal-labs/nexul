import { CalendarClockIcon, Plus } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { StackJobForm } from "@/components/stack/StackJobForm";
import { StackJobRow } from "@/components/stack/StackJobRow";
import { useCreateStackJob, useFetchStackJobs } from "@/hooks/StackJobHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";
import { jobFormSchema, jobFormValues, type JobFormData } from "@/models/StackJob";

interface StackJobsCardProps {
  stack: Stack;
  services: string[];
}

export const StackJobsCard = ({ stack, services }: StackJobsCardProps) => {
  const { data: jobs, isPending, error } = useFetchStackJobs(stack.id);
  const create = useCreateStackJob(stack.id);
  const answer = useStackActions(stack);
  const { open } = useFormDialog();

  const add = () =>
    void open<JobFormData>({
      title: "Add a job",
      description: "It starts off; switch it on once it looks right.",
      schema: jobFormSchema,
      okLabel: "Add job",
      formOptions: { defaultValues: jobFormValues(services) },
      form: <StackJobForm services={services} onSave={(form) => create.mutateAsync(form)} />,
    });

  return (
    <SettingsCard
      id="jobs"
      title="Jobs"
      icon={CalendarClockIcon}
      description="Run a command on a schedule inside a service's running container, with its environment. A run is stopped after an hour, and a job never runs twice at once."
      footer={
        <ActionButton
          permission={["stacks:write", "deploys:write"]}
          projectId={stack.project_id || undefined}
          answer={answer("stacks:write", "deploys:write")}
          verb="change this stack's jobs"
          variant="outline"
          size="sm"
          icon={Plus}
          disabled={!jobs || services.length === 0}
          onClick={add}
        >
          Add job
        </ActionButton>
      }
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {jobs && jobs.length === 0 && <EmptyRow flush>{services.length === 0 ? "A job runs in one of the stack's services. Deploy the stack first." : "No jobs yet."}</EmptyRow>}
      {jobs?.some((job) => job.enabled) && jobs[0]?.blocked && <InlineNotice tone="warning" title="No job runs now">{jobs[0].blocked}</InlineNotice>}
      {jobs && jobs.length > 0 && (
        <EnterList className={settingsListClass}>
          {jobs.map((job) => (
            <StackJobRow key={job.id} stack={stack} job={job} services={services} />
          ))}
        </EnterList>
      )}
    </SettingsCard>
  );
};
