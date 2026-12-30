import { deployOutcome } from "@nexul/client-core/deployOutcome";
import { DeployStatus } from "@nexul/client-core/deployStates";
import { memo } from "react";

import { DeployMark } from "@/components/deploys/DeployMark";
import { Row } from "@/components/Row";
import { When } from "@/components/When";
import { formatCalendarTime } from "@/lib/time";
import { deployTitle, type Deploy } from "@/models/Stack";

interface DeployRowProps {
  deploy: Deploy;
  // The person, rule or pull request that started it; empty when nothing says.
  starter: string;
  inset?: boolean;
  onOpen: (deploy: Deploy) => void;
}

// A deploy by its version. Its mark says it went well, so the words go to who started it, or to what went wrong.
const DeployRowView = ({ deploy, starter, inset = false, onOpen }: DeployRowProps) => {
  const outcome = deployOutcome(deploy.status);
  const words = [(deploy.status !== DeployStatus.Healthy || !starter) && outcome, starter].filter(Boolean).join(" · ");
  return (
    <Row
      inset={inset}
      aria-label={[deployTitle(deploy), outcome, starter, formatCalendarTime(deploy.created_at)].filter(Boolean).join(", ")}
      leading={<DeployMark status={deploy.status} />}
      title={deployTitle(deploy)}
      sub={words}
      trailing={<When iso={deploy.created_at} />}
      onPress={() => onOpen(deploy)}
    />
  );
};

export const DeployRow = memo(DeployRowView);
