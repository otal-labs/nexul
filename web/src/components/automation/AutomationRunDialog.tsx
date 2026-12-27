import { useForm, useWatch } from "react-hook-form";

import { ActionButton } from "@/components/action/ActionButton";
import { AutomationConfigFieldControl } from "@/components/automation/AutomationConfigFieldControl";
import { AutomationRunDetail } from "@/components/automation/AutomationRunDetail";
import { AutomationRunOutcomeBadge } from "@/components/automation/AutomationRunOutcomeBadge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useRunAutomation } from "@/hooks/AutomationRunHooks";
import { configValuesToSave, parseConfigSchema, type Automation, type AutomationConfigField } from "@/models/Automation";

const FORM_ID = "automation-run";

// Named apart from the settings form's fields, which can be on the page behind the dialog under the same names.
const PREFIX = "input-";
const prefixed = (field: AutomationConfigField): AutomationConfigField => ({ ...field, key: PREFIX + field.key });

const RunForm = ({ automation }: { automation: Automation }) => {
  const fields = parseConfigSchema(automation.run_inputs).fields.map(prefixed);
  const form = useForm<Record<string, string>>({
    defaultValues: Object.fromEntries(fields.map((f) => [f.key, f.default ?? (f.type === "boolean" ? "false" : "")])),
  });
  const typed = useWatch({ control: form.control });
  const missing = fields.find((f) => f.required && !typed[f.key]?.trim());
  const start = useRunAutomation(automation.id);
  const run = start.data;
  const onSubmit = (data: Record<string, string>) =>
    start.mutate(Object.fromEntries(Object.entries(configValuesToSave(fields, data)).map(([key, value]) => [key.slice(PREFIX.length), value])));

  return (
    <>
      <DialogBody className="scroll-edge space-y-4">
        <form id={FORM_ID} onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
          {fields.map((field) => (
            <AutomationConfigFieldControl key={field.key} control={form.control} field={field} />
          ))}
        </form>
        {run && (
          <section aria-label="Run result" className="space-y-4 border-t border-border pt-4">
            {run.outcome === "running" && <p className="text-sm">Still running. It shows under Runs once it ends.</p>}
            {run.outcome !== "running" && <AutomationRunOutcomeBadge outcome={run.outcome} />}
            <AutomationRunDetail run={run} />
          </section>
        )}
      </DialogBody>
      <DialogFooter>
        <Button type="submit" form={FORM_ID} disabled={!!missing} title={missing && `${missing.label} is required`} loading={start.isPending}>
          {run ? "Run again" : "Run"}
        </Button>
      </DialogFooter>
    </>
  );
};

// Runs the automation by hand with the values its code asks for; code with no handler for that has no button.
export const AutomationRunDialog = ({ automation }: { automation: Automation }) => {
  if (!automation.run_inputs) return null;
  return (
    <Dialog>
      <DialogTrigger asChild>
        <ActionButton
          permission="automations:run"
          verb="run automations by hand"
          blocked={automation.enabled ? undefined : "Switch the automation on to run it"}
          type="button"
          size="sm"
        >
          Run
        </ActionButton>
      </DialogTrigger>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{automation.name}</DialogTitle>
          <DialogDescription>Runs it now, with the automation's own permissions.</DialogDescription>
        </DialogHeader>
        <RunForm automation={automation} />
      </DialogContent>
    </Dialog>
  );
};
