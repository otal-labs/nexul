import { CircleDashedIcon, CircleCheckIcon } from "lucide-react";

import { releaseStateLabel } from "@nexul/client-core/releases";

import { NoFillBadge } from "@/components/ui/badge";
import type { Release } from "@/models/Release";

interface ReleaseStateMarkProps {
  state: Release["state"];
}

// Planned or shipped, as an icon in its status hue beside plain text.
export const ReleaseStateMark = ({ state }: ReleaseStateMarkProps) => (
  <NoFillBadge
    icon={state === "shipped" ? CircleCheckIcon : CircleDashedIcon}
    color={state === "shipped" ? "text-success" : "text-muted-foreground"}
  >
    {releaseStateLabel(state)}
  </NoFillBadge>
);
