import { GitBranchIcon } from "lucide-react";

import { PageHeader } from "@/components/PageHeader";
import type { Crumb } from "@/components/PageBreadcrumb";
import { RowActions } from "@/components/listpane/RowActions";
import { StackDeployButton } from "@/components/stack/StackDeployButton";
import { StackMetaLine } from "@/components/stack/StackMetaLine";
import { StackWakeButton } from "@/components/stack/StackWakeButton";
import { StackWatchButton } from "@/components/stack/StackWatchButton";
import { ActionButton } from "@/components/action/ActionButton";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useProjectCrumb, useWorkspaceCrumb } from "@/hooks/useCrumbs";
import { useStackActions } from "@/hooks/useStackActions";
import { useStackPermissions } from "@/hooks/useStackPermissions";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Deploy, Stack, StackWithBranches } from "@/models/Stack";

interface StackHeaderSectionProps {
  stack: StackWithBranches;
  // The healthy deploy Rollback goes back to.
  rollbackTo: Deploy | undefined;
  rollbackRefused?: string | undefined;
  image: string | undefined;
}

// An instance stack (a gateway) has no project; Topology is where it lives.
const useStackCrumbs = (stack: Stack): Crumb[] => {
  const workspaceCrumb = useWorkspaceCrumb();
  const projectCrumb = useProjectCrumb(stack.project_id || undefined);
  const canOpenTopology = useAreaAccess()?.("topology") ?? false;
  const wsPath = useWorkspacePath();
  if (stack.project_id) return projectCrumb ? [workspaceCrumb, projectCrumb] : [workspaceCrumb];
  if (canOpenTopology) return [workspaceCrumb, { label: "Topology", to: wsPath("/topology") }];
  return [workspaceCrumb];
};

export const StackHeaderSection = ({ stack, rollbackTo, rollbackRefused, image }: StackHeaderSectionProps) => {
  const wsPath = useWorkspacePath();
  const answer = useStackActions(stack);
  const crumbs = useStackCrumbs(stack);
  const { menu, manages } = useStackPermissions(stack);

  return (
    <div>
      <PageHeader
        className="border-b-0 pb-0"
        crumbs={crumbs}
        title={stack.name}
        actions={
          <div className="flex items-center gap-2">
            {(!stack.managed || !!stack.template) && !!stack.project_id && (
              <ActionButton
                permission={["stacks:write", "projects:write"]}
                projectId={stack.project_id}
                answer={answer("stacks:write")}
                verb="attach repositories"
                variant="outline"
                size="sm"
                icon={GitBranchIcon}
                to={wsPath(`/wizard/project/repository?stack=${stack.id}`)}
              >
                Attach repository
              </ActionButton>
            )}
            {stack.sleep?.asleep && <StackWakeButton stack={stack} sleep={stack.sleep} />}
            <StackDeployButton stack={stack} rollbackTo={rollbackTo} rollbackRefused={rollbackRefused} image={image} />
            <StackWatchButton stackId={stack.id} />
            {manages && <RowActions itemLabel={stack.name} {...menu} />}
          </div>
        }
      />
      {/* Under the title row, not beside it, so the facts take the page's width rather than what the actions leave. */}
      <div className="mt-2 text-sm text-muted-foreground">
        <StackMetaLine stack={stack} image={image} />
        {stack.sleep?.error && <p className="mt-1 text-xs text-destructive wrap-anywhere">{`It could not be woken: ${stack.sleep.error}`}</p>}
        {stack.sleep?.unavailable && <p className="mt-1 text-xs">{`Never sleeps, although its branch rule allows it. ${stack.sleep.unavailable}`}</p>}
      </div>
    </div>
  );
};
