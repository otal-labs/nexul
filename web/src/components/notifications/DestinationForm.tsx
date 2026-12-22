import { Controller } from "react-hook-form";

import { DESTINATION_KINDS, destinationKindLabel } from "@nexul/client-core/notificationDestinations";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { DestinationEventsField } from "@/components/notifications/DestinationEventsField";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { PROJECT_ALL, type DestinationFormData } from "@/models/NotificationDestination";

const urlPlaceholder: Record<DestinationFormData["kind"], string> = {
  slack: "https://hooks.slack.com/services/…",
  discord: "https://discord.com/api/webhooks/…",
  webhook: "https://alerts.example.com/nexul",
};

interface DestinationFormProps {
  // Editing keeps the kind and lets a blank URL keep the saved one.
  editing?: boolean;
  onSave: (data: DestinationFormData, opened: DestinationFormData) => Promise<unknown>;
}

export const DestinationForm = ({ editing = false, onSave }: DestinationFormProps) => {
  const { control, onSubmit, watch } = useFormDialogContext<DestinationFormData>();
  const { data: projects = [] } = useFetchProjects();
  const kind = watch("kind");

  onSubmit(async (data, opened) => {
    await onSave(data, opened);
    return data;
  });

  return (
    <div className="space-y-4">
      <FormInput control={control} name="name" id="destination-name" label="Name" placeholder="#ops" autoFocus autoComplete="off" data-1p-ignore />
      {!editing && (
        <div className="space-y-2">
          <label htmlFor="destination-kind" className="text-sm font-medium">
            Type
          </label>
          <Controller
            control={control}
            name="kind"
            render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id="destination-kind" aria-label="Type" onBlur={field.onBlur}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {DESTINATION_KINDS.map((k) => (
                    <SelectItem key={k} value={k}>
                      {destinationKindLabel[k]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
      )}
      <FormInput
        control={control}
        name="url"
        id="destination-url"
        label={editing ? "New URL (leave blank to keep it)" : "Webhook URL"}
        placeholder={urlPlaceholder[kind]}
        autoComplete="off"
        data-1p-ignore
      />
      <DestinationEventsField />
      <div className="space-y-2">
        <label htmlFor="destination-project" className="text-sm font-medium">
          Project
        </label>
        <Controller
          control={control}
          name="project_id"
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger id="destination-project" aria-label="Project" onBlur={field.onBlur}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={PROJECT_ALL}>Every project</SelectItem>
                {projects.map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        />
      </div>
    </div>
  );
};
