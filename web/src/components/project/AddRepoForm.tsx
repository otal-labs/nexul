import { gitHostKindLabel } from "@nexul/client-core/gitHosts";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { FormSelect } from "@/components/ticket/FormSelect";
import { useFetchGitHosts } from "@/hooks/GitHostHooks";
import { useAddProjectRepo } from "@/hooks/ProjectHooks";
import type { AddProjectRepoFormData } from "@/models/Project";

interface AddRepoFormProps {
  projectId: string;
}

export const AddRepoForm = ({ projectId }: AddRepoFormProps) => {
  const { control, onSubmit } = useFormDialogContext<AddProjectRepoFormData>();
  const addRepo = useAddProjectRepo();
  const { data: hosts = [] } = useFetchGitHosts();

  onSubmit(async (data) => {
    await addRepo.mutateAsync({ projectId, ...data });
    return data;
  });

  return (
    <div className="space-y-4">
      <FormInput control={control} name="owner" label="Repository owner" placeholder="owner" autoFocus />
      <FormInput control={control} name="name" label="Repository name" placeholder="repo name" />
      {hosts.length > 0 && (
        <FormSelect
          control={control}
          name="host"
          label="Git host"
          placeholder="GitHub"
          options={hosts.map((h) => ({ value: h.key, label: `${h.key} · ${gitHostKindLabel[h.kind]}` }))}
        />
      )}
    </div>
  );
};
