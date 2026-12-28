import { useId, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { useShallow } from "zustand/react/shallow";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FormInput } from "@/components/FormInput";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ActionButton } from "@/components/action/ActionButton";
import { Button } from "@/components/ui/button";
import { EnvModeToggle, type EnvMode } from "@/components/wizard/EnvModeToggle";
import { EnvPasteField } from "@/components/wizard/EnvPasteField";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import { WizardSkipLink } from "@/components/wizard/WizardSkipLink";
import { useDeployToAnswer } from "@/hooks/RunnerHooks";
import { useDeployStack, useFetchStack, useUpdateStackEnv } from "@/hooks/StackHooks";
import { useProjectWizardStore } from "@/stores/projectWizardStore";
import type { Stack } from "@/models/Stack";
import { formatEnvFile, parseEnvFile } from "@/models/EnvFile";
import { rebaseEnv } from "@/models/StackEnv";

interface WizardEnvStepProps {
  stackId: string;
  envKeys: string[];
  onDone: () => void;
  onBack?: (() => void) | undefined;
  onSkip?: (() => void) | undefined;
}

export const WizardEnvStep = ({ stackId, ...props }: WizardEnvStepProps) => {
  const { data: stack, isPending, error } = useFetchStack(stackId);
  return (
    <div>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} title="Couldn't load the stack." />}
      {error && <WizardFooter onBack={props.onBack} skip={props.onSkip && <WizardSkipLink onClick={props.onSkip} />} />}
      {stack && <WizardEnvForm key={stack.id} stack={stack} {...props} />}
    </div>
  );
};

const filledIn = (env: Record<string, string>): Record<string, string> => Object.fromEntries(Object.entries(env).filter(([, value]) => value.trim() !== ""));

interface WizardEnvFormProps extends Omit<WizardEnvStepProps, "stackId"> {
  stack: Stack;
}

const WizardEnvForm = ({ stack, envKeys, onDone, onBack, onSkip }: WizardEnvFormProps) => {
  const { envValues, madeThisRun } = useProjectWizardStore(
    useShallow((s) => ({ envValues: s.envValues, madeThisRun: !!s.stackId })),
  );
  const initialValues = { ...stack.env, ...envValues };
  const [opened, setOpened] = useState(() => filledIn(stack.env ?? {}));
  const setEnvValues = useProjectWizardStore((s) => s.setEnvValues);
  const updateEnv = useUpdateStackEnv();
  const deployStack = useDeployStack();
  const deployTo = useDeployToAnswer(stack.machine);
  // Every key needs a default (even "") — an RHF field left out of defaultValues renders uncontrolled, then
  // flips to controlled the moment it's typed into, which React (rightly) warns about.
  const formId = useId();
  const form = useForm<Record<string, string>>({
    defaultValues: Object.fromEntries(envKeys.map((key) => [key, initialValues[key] ?? ""])),
  });
  const [mode, setMode] = useState<EnvMode>("fields");
  const [switched, setSwitched] = useState(false);
  const [text, setText] = useState("");
  // Keys beyond the detected ones have no field; they ride along in Paste and are still saved.
  const [extras, setExtras] = useState(() => Object.fromEntries(Object.entries(initialValues).filter(([key]) => !envKeys.includes(key))));
  const parsed = useMemo(() => parseEnvFile(text), [text]);
  const pasteBlocked = mode === "paste" && parsed.invalidLines.length > 0;
  // A service from an earlier run only redeploys when a value changed; this run's own waits here for its first deploy.
  const unchanged = !madeThisRun && !form.formState.isDirty && !switched;

  const changeMode = (next: EnvMode) => {
    setSwitched(true);
    if (next === "paste") setText(formatEnvFile({ ...extras, ...form.getValues() }, [...envKeys, ...Object.keys(extras)]));
    if (next === "fields") {
      form.reset(Object.fromEntries(envKeys.map((key) => [key, parsed.values[key] ?? ""])));
      setExtras(Object.fromEntries(Object.entries(parsed.values).filter(([key]) => !envKeys.includes(key))));
    }
    setMode(next);
  };

  const onSubmit = async (data: Record<string, string>) => {
    if (pasteBlocked) return;
    const entered = mode === "paste" ? parsed.values : { ...extras, ...data };
    const filled = filledIn(entered);
    try {
      await updateEnv.mutateAsync({ ...stack, env: rebaseEnv(opened, filled, stack.env ?? {}) });
      setOpened(filled);
      setEnvValues(filled);
      await deployStack.mutateAsync({ stackId: stack.id, ref: stack.build_source?.branch ?? "" });
      onDone();
    } catch {
      // Errors surface through the hook's toast; saving is retry-safe.
    }
  };

  return (
    <form id={formId} onSubmit={form.handleSubmit(onSubmit)} className="space-y-5">
      <div className="flex">
        <EnvModeToggle mode={mode} onMode={changeMode} fieldsDisabled={pasteBlocked} />
      </div>
      {mode === "fields" &&
        envKeys.map((key) => <FormInput key={key} control={form.control} name={key} label={key} placeholder="optional" />)}
      {mode === "fields" && Object.keys(extras).length > 0 && (
        <p className="text-xs text-muted-foreground">Also saving: {Object.keys(extras).join(", ")}</p>
      )}
      {mode === "paste" && <EnvPasteField text={text} onText={setText} parsed={parsed} />}
      <WizardFooter onBack={onBack} skip={onSkip && <WizardSkipLink onClick={onSkip} />}>
        {unchanged && (
          <Button type="button" onClick={onDone}>
            Continue
          </Button>
        )}
        {!unchanged && deployTo && (
          <ActionButton permission={["machines:deploy", "stacks:write", "deploys:write"]} answer={deployTo} projectId={stack.project_id} verb="save the environment and deploy" type="submit" form={formId} disabled={pasteBlocked} loading={updateEnv.isPending || deployStack.isPending}>
            Save & deploy
          </ActionButton>
        )}
      </WizardFooter>
    </form>
  );
};
