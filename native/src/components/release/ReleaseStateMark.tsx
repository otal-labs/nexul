import { releaseStateLabel, type ReleaseState } from "@nexul/client-core/releases";

import { StatusDone, StatusTodo } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { cn } from "@/lib/utils";

// Planned or shipped, as the ring or the filled disc a ticket's stages use.
export const ReleaseStateMark = ({ state }: { state: ReleaseState }) => (
  <Icon
    as={state === "shipped" ? StatusDone : StatusTodo}
    className={cn("size-[18px]", state === "shipped" ? "text-success" : "text-muted-foreground")}
    aria-label={releaseStateLabel(state)}
  />
);
