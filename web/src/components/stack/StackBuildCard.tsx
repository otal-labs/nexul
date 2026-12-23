import { useId } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { PackageIcon } from "lucide-react";
import { useForm } from "react-hook-form";

import { SettingsCard } from "@/components/settings/SettingsCard";
import { RailpackFields } from "@/components/stack/RailpackFields";
import { RailpackFormSchema, railpackDefaults, railpackFrom, type RailpackFormData } from "@/components/stack/railpackForm";
import { Button } from "@/components/ui/button";
import { useUpdateStack } from "@/hooks/StackHooks";
import type { RailpackBuild, Stack } from "@/models/Stack";

interface StackBuildCardProps {
  stack: Stack;
  build: RailpackBuild;
}

export const StackBuildCard = ({ stack, build }: StackBuildCardProps) => {
  const update = useUpdateStack();
  const formId = useId();
  const form = useForm<RailpackFormData>({ values: railpackDefaults(build), resolver: zodResolver(RailpackFormSchema) });
  const save = (data: RailpackFormData) => update.mutate({ ...stack, build_source: { ...stack.build_source, railpack: railpackFrom(data) } });
  return (
    <SettingsCard
      id="build"
      title="Build"
      icon={PackageIcon}
      description="The repository has no Dockerfile, so Railpack builds it. A Dockerfile in a later commit is used instead. Takes effect on the next deploy."
      footer={
        <Button type="submit" form={formId} size="sm" loading={update.isPending} disabled={!form.formState.isDirty}>
          Save
        </Button>
      }
    >
      <form id={formId} onSubmit={form.handleSubmit(save)}>
        <RailpackFields control={form.control} variables />
      </form>
    </SettingsCard>
  );
};
