import { zodResolver } from "@hookform/resolvers/zod";
import { Activity } from "lucide-react";
import { Controller, useWatch } from "react-hook-form";
import { toast } from "sonner";

import type { StatusPageView } from "@nexul/client-core/statusPage";

import { errorMessage } from "@/api/client";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { CopyButton } from "@/components/settings/CopyButton";
import { GatedSaveBar } from "@/components/settings/GatedSaveBar";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { StatusIncidentList } from "@/components/status/StatusIncidentList";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useFetchServices } from "@/hooks/ServiceHooks";
import { useFetchStatusPage, useSaveStatusPage } from "@/hooks/StatusPageHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFlash } from "@/hooks/useFlash";
import { useRecordForm } from "@/hooks/useRecordForm";
import { trackSave } from "@/lib/trackSave";
import type { ServiceDef } from "@/models/Service";
import { StatusPageFormSchema, statusPageInput, statusPageServices, statusPageValues, type StatusPageFormData } from "@/models/StatusPage";

const checked = zodResolver(StatusPageFormSchema);

const FORM_ID = "status-page-form";
const TITLE = "Status page";
const DESCRIPTION = "A public page with the services you list, under the names you give them, their state and their incidents of the last 30 days.";

interface StatusPageSectionProps {
  projectId: string;
}

export const StatusPageSection = ({ projectId }: StatusPageSectionProps) => {
  const view = useFetchStatusPage(projectId);
  const services = useFetchServices(projectId);
  const error = view.error ?? services.error;
  return (
    <>
      {(view.isPending || services.isPending) && !error && (
        <SettingsCard id="status-page" title={TITLE} icon={Activity}>
          <LoadingDisplay />
        </SettingsCard>
      )}
      {error && (
        <SettingsCard id="status-page" title={TITLE} icon={Activity}>
          <ErrorDisplay error={error} />
        </SettingsCard>
      )}
      {view.data && services.data && <StatusPageBody projectId={projectId} view={view.data} services={services.data} />}
      {view.data?.page && <StatusIncidentList projectId={projectId} incidents={view.data.incidents} />}
    </>
  );
};

interface StatusPageBodyProps {
  projectId: string;
  view: StatusPageView;
  services: ServiceDef[];
}

// What strangers read is only what is typed here: a listed service shows under its display name, never its own.
const StatusPageBody = ({ projectId, view, services }: StatusPageBodyProps) => {
  const save = useSaveStatusPage(projectId);
  const [saved, flash] = useFlash();
  const disabled = useActionState({ permission: "stacks:publish", projectId }).state !== "live";
  const listable = statusPageServices(view, services);
  const form = useRecordForm<StatusPageFormData>({
    disabled,
    values: statusPageValues(view, services),
    // An edit to a service deleted meanwhile stays in the form with no row to show it, so it is left out here.
    resolver: (data, ...rest) => checked({ ...data, rows: Object.fromEntries(listable.flatMap(({ id }) => (data.rows[id] ? [[id, data.rows[id]]] : []))) }, ...rest),
  });
  const rows = useWatch({ control: form.control, name: "rows" });
  const errors = form.formState.errors;

  const onSubmit = form.handleSubmit(async (data) => {
    const settle = trackSave(form);
    try {
      await save.mutateAsync(statusPageInput(data, listable));
      settle(data);
      flash();
    } catch (err) {
      toast.error(errorMessage(err));
    }
  });

  return (
    <SettingsCard
      id="status-page"
      title={TITLE}
      description={DESCRIPTION}
      icon={Activity}
      aside={<SettingsStatus tone={view.page?.public ? "success" : "muted"}>{view.page?.public ? "Public" : "Off"}</SettingsStatus>}
      footer={
        <GatedSaveBar
          permission="stacks:publish"
          projectId={projectId}
          verb="publish the status page"
          form={FORM_ID}
          dirty={form.formState.isDirty}
          saving={form.formState.isSubmitting}
          saved={saved}
          onDiscard={() => form.reset()}
        />
      }
    >
      <form id={FORM_ID} onSubmit={onSubmit} className="@container">
        <SettingsRows>
          <SettingsRow
            label="Public"
            description={errors.public?.message ?? "Anyone with the address reads it. Turned off, the address stops working at once; on again, it gets a new one."}
            htmlFor="status-public"
          >
            <Controller
              control={form.control}
              name="public"
              render={({ field }) => <Switch id="status-public" checked={field.value} onCheckedChange={field.onChange} disabled={field.disabled} />}
            />
          </SettingsRow>
          {view.page?.url && (
            <SettingsRow label="Address" stacked>
              <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
                <a href={view.page.url} target="_blank" rel="noreferrer" className="min-w-0 font-mono text-xs break-all underline decoration-border underline-offset-4 hover:decoration-current">
                  {view.page.url}
                </a>
                <CopyButton value={view.page.url} label="Copy address" iconOnly variant="ghost" />
              </div>
            </SettingsRow>
          )}
          <SettingsRow label="Title" description={errors.title?.message ?? "The page's heading, such as your product's name."} htmlFor="status-title">
            <Input id="status-title" className="@[27rem]:w-64" placeholder="Acme" {...form.register("title")} />
          </SettingsRow>
          <SettingsRow label="Services" description="Tick a service to list it, and name it as strangers should read it." stacked>
            {listable.length === 0 && <EmptyRow>This project deploys nothing yet.</EmptyRow>}
            {listable.length > 0 && (
              <ul className="divide-y divide-border rounded-md border border-border">
                {listable.map(({ id, name }) => (
                  <li key={id} className="flex flex-col gap-2 px-3 py-2.5 @[27rem]:flex-row @[27rem]:items-center @[27rem]:gap-4">
                    <label className="flex min-w-0 flex-1 items-center gap-3 text-sm">
                      <Controller
                        control={form.control}
                        name={`rows.${id}.listed`}
                        render={({ field }) => <Checkbox checked={field.value} onCheckedChange={(on) => field.onChange(on === true)} disabled={field.disabled} />}
                      />
                      <span className="min-w-0 truncate font-mono text-xs">{name}</span>
                    </label>
                    <div className="space-y-1 @[27rem]:w-64">
                      <Input
                        aria-label={`Display name for ${name}`}
                        placeholder="Display name"
                        disabled={disabled || !rows[id]?.listed}
                        {...form.register(`rows.${id}.name`)}
                      />
                      {errors.rows?.[id]?.name && <p className="text-xs text-destructive">{errors.rows[id].name.message}</p>}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </SettingsRow>
        </SettingsRows>
      </form>
    </SettingsCard>
  );
};
