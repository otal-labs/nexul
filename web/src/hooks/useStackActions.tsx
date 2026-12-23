import type { PermissionAction } from "@nexul/client-core/permissionActions";
import type { EntityAnswer } from "@nexul/client-core/actionState";

import { useEntityActions } from "@/hooks/useEntityActions";
import type { Stack } from "@/models/Stack";

// An instance stack answers to its instance area and a branch deployment to its base stack, so neither is explained. For an
// action that takes several permissions, the answer is the first refusal: Deploy to missing on the machine refuses deploys:write.
export const useStackActions = (stack: Pick<Stack, "id" | "project_id" | "derived_from"> | undefined): ((...permissions: PermissionAction[]) => EntityAnswer | undefined) => {
  const answer = useEntityActions("stack", stack?.id ?? "", !!stack?.project_id && !stack.derived_from);
  return (...permissions) => {
    const answers = permissions.map(answer);
    return answers.find((a) => a?.allowed === false) ?? answers[0];
  };
};
