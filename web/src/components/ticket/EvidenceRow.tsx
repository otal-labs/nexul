import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

// The row pattern of the Reviews list: hairline rows, the icon carrying the status hue, the words plain.
export const EvidenceRow = ({ icon: Icon, iconClass, children, stale }: { icon: LucideIcon; iconClass: string; children: ReactNode; stale?: boolean }) => (
  <li className={cn("flex min-w-0 gap-3 px-4 py-3", stale && "opacity-60")} data-stale={stale ? "true" : undefined}>
    <Icon className={cn("mt-0.5 size-4 shrink-0", iconClass)} aria-hidden />
    <div className="min-w-0 flex-1 space-y-1">{children}</div>
  </li>
);
