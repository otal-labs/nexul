import { zodResolver } from "@hookform/resolvers/zod";
import { useId } from "react";
import { useForm } from "react-hook-form";
import { useNavigate } from "react-router";

import { Fact } from "@/components/Fact";
import { FormInput } from "@/components/FormInput";
import { MachinePicker } from "@/components/MachinePicker";
import { ActionButton } from "@/components/action/ActionButton";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { TemplateNotDeployed } from "@/components/wizard/TemplateNotDeployed";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import { useCreateStack } from "@/hooks/StackHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { filledValues, templateFormSchema, type ServiceTemplate, type TemplateFormData } from "@/models/ServiceTemplate";
import { deployPath } from "@/models/Stack";

interface TemplateSettingsStepProps {
  template: ServiceTemplate;
  projectId: string;
  onBack: () => void;
}

export const TemplateSettingsStep = ({ template, projectId, onBack }: TemplateSettingsStepProps) => {
  const createStack = useCreateStack();
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const formId = useId();
  const form = useForm<TemplateFormData>({
    defaultValues: {
      name: template.id,
      machine: "",
      env: Object.fromEntries(template.variables.map((v) => [v.name, v.default ?? ""])),
    },
    resolver: zodResolver(templateFormSchema(template)),
  });

  const onSubmit = async ({ name, machine, env }: TemplateFormData) => {
    try {
      const stack = await createStack.mutateAsync({
        project_id: projectId,
        name,
        machine,
        strategy: "compose",
        template: template.id,
        env: filledValues(env),
        deploy: true,
      });
      if (stack.deploy) await navigate(wsPath(deployPath(stack.deploy)), { replace: true });
    } catch {
      // Errors surface through the hook's toast; nothing was made, so the form is ready for another try.
    }
  };

  const made = createStack.data;
  if (made?.deploy_error) return <TemplateNotDeployed stack={made} reason={made.deploy_error} />;

  return (
    <form id={formId} onSubmit={form.handleSubmit(onSubmit)} className="space-y-5">
      <FormInput control={form.control} name="name" label="Name" />
      <MachinePicker control={form.control} name="machine" />
      {template.variables.map((v) => (
        <div key={v.name} className="space-y-2">
          <FormInput
            control={form.control}
            name={`env.${v.name}`}
            label={v.optional ? `${v.label} (optional)` : v.label}
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
            {...(v.secret && { type: "password", autoComplete: "new-password", placeholder: "Leave empty to generate one" })}
          />
          {v.hint && <SettingsHint>{v.hint}</SettingsHint>}
        </div>
      ))}
      <dl className="grid grid-cols-2 gap-x-6 gap-y-5 border-t border-border pt-5">
        <Fact label={template.images.length > 1 ? "Images" : "Image"}>
          {template.images.map((image) => (
            <span key={image} className="font-mono text-xs break-all">{image}</span>
          ))}
        </Fact>
        <Fact label="Port">
          <span className="font-mono text-xs">{template.port}</span>
        </Fact>
        <Fact label="Backup">{template.backup}</Fact>
        <Fact label="First steps">{template.first_steps}</Fact>
        {template.volumes.length > 0 && <Fact label="Volume">Its data stays on the machine when the stack is deleted, and a new stack of the same name is refused while it is there.</Fact>}
      </dl>
      <WizardFooter onBack={onBack}>
        <ActionButton permission={["stacks:write", "deploys:write"]} projectId={projectId} verb="create stacks and deploy" type="submit" form={formId} loading={createStack.isPending}>
          Create & deploy
        </ActionButton>
      </WizardFooter>
    </form>
  );
};
