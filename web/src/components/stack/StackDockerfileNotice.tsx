import { InlineNotice } from "@/components/InlineNotice";
import type { Deploy } from "@/models/Stack";

// Said on the first deploy that found a Dockerfile in a stack built without one, until the deploy after it.
export const StackDockerfileNotice = ({ deploys }: { deploys: Deploy[] }) => {
  const [latest, before] = deploys;
  if (latest?.built_with !== "dockerfile" || before?.built_with === "dockerfile") return null;
  return (
    <InlineNotice tone="info" title="The repository has a Dockerfile now">
      The last deploy used it instead of Railpack, and later ones do while it is there.
    </InlineNotice>
  );
};
