import { Link } from "react-router";

import type { WaitingPush } from "@nexul/client-core/deployPages";
import { shortSha } from "@nexul/client-core/ticketEvidence";

import { InlineNotice } from "@/components/InlineNotice";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Stack } from "@/models/Stack";

interface StackWaitingPushNoticeProps {
  stack: Stack;
  push: WaitingPush;
}

// Says which commit goes out next by itself and what holds it; it goes once that commit is being deployed.
export const StackWaitingPushNotice = ({ stack, push }: StackWaitingPushNoticeProps) => {
  const wsPath = useWorkspacePath();
  return (
    <InlineNotice tone="info" title={`A push to ${push.branch} is waiting`}>
      <span className="font-mono text-foreground">{shortSha(push.commit)}</span>
      {push.waits_for === "deploy" && (
        <>
          {" deploys once "}
          <Link to={wsPath(`/stacks/${stack.id}/deploys/${push.deploy_id}`)} className="text-foreground underline underline-offset-2">
            the current deploy
          </Link>
          {" ends."}
        </>
      )}
      {push.waits_for === "runner" && ` deploys once a runner on ${stack.machine} that reads ${push.manager} connects.`}
      {push.waits_for === "start" && " is about to deploy."}
    </InlineNotice>
  );
};
