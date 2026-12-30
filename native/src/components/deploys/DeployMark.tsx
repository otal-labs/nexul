import { DeployStatus } from "@nexul/client-core/deployStates";

import { Orbit } from "@/components/Orbit";
import { StatusDone, StatusCancelled, Clock } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";

// How a deploy went, or that it is under way. One that waits for a runner stands still.
export const DeployMark = ({ status, waiting = false }: { status: DeployStatus; waiting?: boolean }) => (
  <>
    {status === DeployStatus.Healthy && <Icon as={StatusDone} className="size-5 text-success" />}
    {status === DeployStatus.Failed && <Icon as={StatusCancelled} className="size-5 text-destructive" />}
    {(status === DeployStatus.Pending || status === DeployStatus.Running) && !waiting && <Orbit size={20} live />}
    {status === DeployStatus.Pending && waiting && <Icon as={Clock} className="size-5 text-muted-foreground" />}
  </>
);
