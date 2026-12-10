import { ReleaseForm } from "@/components/release/ReleaseForm";
import { useCreateRelease, useUpdateRelease } from "@/hooks/ReleaseHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { ReleaseFormSchema, type Release, type ReleaseFormData } from "@/models/Release";

// Opens New release in projectId, or Edit release when given one; the control that calls it gates itself.
export const useReleaseDialog = (projectId: string) => {
  const { open } = useFormDialog();
  const create = useCreateRelease();
  const update = useUpdateRelease();
  return (release?: Release) =>
    open<ReleaseFormData>({
      title: release ? "Edit release" : "New release",
      schema: ReleaseFormSchema,
      okLabel: release ? "Save" : "Add release",
      form: (
        <ReleaseForm
          onSave={(input) =>
            release ? update.mutateAsync({ id: release.id, ...input }) : create.mutateAsync({ project_id: projectId, ...input })
          }
        />
      ),
      formOptions: { defaultValues: { name: release?.name ?? "", date: release?.date ?? "" } },
    });
};
