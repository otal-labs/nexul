import { StackBuildCard } from "@/components/stack/StackBuildCard";
import { StackBuildMachineCard } from "@/components/stack/StackBuildMachineCard";
import { StackEnvironmentForm } from "@/components/stack/StackEnvironmentForm";
import { StackEnvironmentKeys } from "@/components/stack/StackEnvironmentKeys";
import { StackNexulAccessCard } from "@/components/stack/StackNexulAccessCard";
import { StackSecretReaderWarning } from "@/components/stack/StackSecretReaderWarning";
import { useActionState } from "@/hooks/useActionState";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";
import { referenceManagers } from "@/utils/SecretReaderUtility";

interface StackEnvironmentSectionProps {
  stack: Stack;
  // The image this stack currently runs, for Deploy now.
  image: string | undefined;
}

// Someone who can change the stack edits its variables, values hidden until revealed; everyone else is sent the keys only.
export const StackEnvironmentSection = ({ stack, image }: StackEnvironmentSectionProps) => {
  const answer = useStackActions(stack);
  const write = useActionState({ permission: "stacks:write", projectId: stack.project_id || undefined, answer: answer("stacks:write") });
  const keys = Object.keys(stack.env ?? {}).sort();
  const derived = !!stack.derived_from;
  const editable = !derived && !stack.env_masked && write.state === "live";

  return (
    <>
      {!stack.env_masked && referenceManagers(stack.env).length > 0 && <StackSecretReaderWarning stack={stack} />}
      {derived && (
        <StackEnvironmentKeys keys={keys} description="A branch deployment takes its variables from the base stack and the branch rule's overrides." />
      )}
      {!derived && !editable && (
        <StackEnvironmentKeys keys={keys} description="You can see which variables are set. Their values are hidden from you." />
      )}
      {editable && <StackEnvironmentForm stack={stack} image={image} />}
      {editable && stack.build_source?.railpack && <StackBuildCard stack={stack} build={stack.build_source.railpack} />}
      {editable && !!stack.build_source && <StackBuildMachineCard stack={stack} />}
      {!derived && !!stack.project_id && !stack.template && <StackNexulAccessCard stack={stack} />}
    </>
  );
};
