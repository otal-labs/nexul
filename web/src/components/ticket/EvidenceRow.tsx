import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

// The Reviews list's row: hairlines, the icon in the status hue, the words plain; a stale row says so in words, never faded.
export const EvidenceRow = ({ icon: Icon, iconClass, children, stale }: { icon: LucideIcon; iconClass: string; children: ReactNode; stale?: boolean }) => (
  <li className="flex min-w-0 gap-3 px-4 py-3" data-stale={stale ? "true" : undefined}>
    <Icon className={cn("mt-0.5 size-4 shrink-0", iconClass)} aria-hidden />
    <div className="min-w-0 flex-1 space-y-1">{children}</div>
  </li>
);
