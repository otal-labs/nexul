import { SirenIcon } from "lucide-react";

import type { OnCallShift } from "@nexul/client-core/onCall";

import { DUE_BOX, WEEK_ROW } from "@/components/calendar/entryLayout";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { cn } from "@/lib/utils";

interface OnCallRowProps {
  shifts: OnCallShift[];
  detailed?: boolean;
}

// Who takes over the week that starts on this day, one line however many projects have a rotation.
export const OnCallRow = ({ shifts, detailed = false }: OnCallRowProps) => {
  const { data: projects } = useFetchProjects();
  const who = shifts.map((s) => `${s.login}${detailed ? "" : " on call"}${s.for ? ` for ${s.for}` : ""} (${projects?.find((p) => p.id === s.project_id)?.name ?? "a project"})`).join(", ");
  return (
    <div title={who} className={detailed ? cn(WEEK_ROW, "px-1.5 text-sm") : cn(DUE_BOX, "hover:bg-foreground/[0.04]")}>
      <span className={cn("flex items-center gap-1.5 text-muted-foreground", !detailed && "@max-[55rem]:hidden")}>
        {detailed && <span aria-hidden className="size-1.5 shrink-0" />}
        <SirenIcon className="size-3 shrink-0" aria-hidden />
        {detailed && <span className="relative top-px text-xs">On call</span>}
      </span>
      <span className="truncate">{who}</span>
    </div>
  );
};
