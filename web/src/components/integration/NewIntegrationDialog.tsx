import { zodResolver } from "@hookform/resolvers/zod";
import { Plus } from "lucide-react";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";

import { PermissionLevels } from "@/components/access/PermissionLevels";
import { ActionButton } from "@/components/action/ActionButton";
import { FormInput } from "@/components/FormInput";
import { IntegrationSecrets } from "@/components/integration/IntegrationSecrets";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useFetchScopeCatalog } from "@/hooks/AutomationHooks";
import { useCreateIntegration } from "@/hooks/IntegrationHooks";
import { IntegrationFormSchema, type IntegrationFormData } from "@/models/Integration";

export const NewIntegrationDialog = () => {
  const [open, setOpen] = useState(false);
  const create = useCreateIntegration();
  const { data: scopeCatalog = [] } = useFetchScopeCatalog();
  const form = useForm<IntegrationFormData>({ defaultValues: { name: "", webhook_url: "", scopes: [] }, resolver: zodResolver(IntegrationFormSchema) });
  const created = create.data;

  // A refusal is the hook's toast; the form stays open to retry.
  const onSubmit = (data: IntegrationFormData) => create.mutateAsync(data).catch(() => undefined);

  const onOpenChange = (next: boolean) => {
    setOpen(next);
    if (next) return;
    create.reset();
    form.reset();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogTrigger asChild>
        <ActionButton permission="integrations:write" verb="add integrations" variant="outline" icon={Plus} type="button">
          Add integration
        </ActionButton>
      </DialogTrigger>
      {/* A stray click outside must not take the token with it. */}
      <DialogContent className="sm:max-w-xl" onInteractOutside={(e) => created && e.preventDefault()}>
        <DialogHeader>
          <DialogTitle>{created ? `${created.install.name} added` : "Add an integration"}</DialogTitle>
          <DialogDescription>
            {created ? "Give these to your service, then pick its events in the list." : "A service of yours that calls this instance, and hears about events at its webhook URL."}
          </DialogDescription>
        </DialogHeader>
        {!created && (
          <DialogBody className="scroll-edge">
            <form id="new-integration" onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
              <FormInput control={form.control} name="name" label="Name" placeholder="e.g. Status relay" />
              <FormInput control={form.control} name="webhook_url" label="Webhook URL (optional)" className="font-mono" placeholder="https://relay.example.com/nexul" />
              <Controller
                control={form.control}
                name="scopes"
                render={({ field, fieldState }) => (
                  <fieldset className="@container space-y-2">
                    <legend className="text-sm font-medium">What its token may do</legend>
                    <PermissionLevels entries={scopeCatalog} value={field.value} onChange={field.onChange} />
                    {fieldState.error && (
                      <p role="alert" className="text-sm text-destructive">
                        {fieldState.error.message}
                      </p>
                    )}
                  </fieldset>
                )}
              />
            </form>
          </DialogBody>
        )}
        {created && (
          <DialogBody>
            <IntegrationSecrets created={created} />
          </DialogBody>
        )}
        <DialogFooter>
          {!created && (
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
          )}
          {!created && (
            <Button type="submit" form="new-integration" loading={form.formState.isSubmitting}>
              Add integration
            </Button>
          )}
          {created && (
            <Button type="button" onClick={() => onOpenChange(false)}>
              Done
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
