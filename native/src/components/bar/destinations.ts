import { usePathname, type Href } from "expo-router";

import {
  Activity, AutomationsFilled, BellRing, CalendarFilled, ComputersFilled, DocsFilled, MemoriesFilled, PlaysFilled, RunnersFilled, Brain, CalendarDays, DatabaseBackup, FileArchive, FileText, Import, Laptop, Server, ShieldCheck, UserCheck, Workflow, Zap, type Glyph,
} from "@/components/ui/glyphs";
import { useShowAccessReview } from "@/hooks/AccessReviewHooks";
import { useShowAuditRow } from "@/hooks/AuditChainHooks";
import { useShowInstanceRows } from "@/hooks/BackupHooks";
import { useShowExportsRow } from "@/hooks/ExportHooks";
import { useShowDestinationsRow } from "@/hooks/NotificationDestinationHooks";
import { useShowRunnersRow } from "@/hooks/RunnerHooks";
import { useAreaAccess, useFetchMyRole } from "@/hooks/WorkspaceHooks";

export interface Destination {
  label: string;
  icon: Glyph;
  // Its filled twin, for the bar while the place is open.
  on?: Glyph;
  href: Href & string;
}

// Everything outside the four tabs that the viewer may open: first what a team works in, then what runs the instance.
export const useDestinations = (): { work: Destination[]; admin: Destination[] } => {
  const can = useAreaAccess();
  const showRunners = useShowRunnersRow();
  const showInstance = useShowInstanceRows();
  const showAudit = useShowAuditRow();
  const showAccessReview = useShowAccessReview();
  const showDestinations = useShowDestinationsRow();
  const showExports = useShowExportsRow();
  // The server lets only a workspace Owner import.
  const showImport = useFetchMyRole().data?.roles?.some((role) => role.is_owner) === true;
  const shown = (rows: (Destination | false | undefined)[]) => rows.filter((row): row is Destination => !!row);
  return {
    work: shown([
      { label: "Docs", icon: FileText, on: DocsFilled, href: "/more/docs" },
      { label: "Calendar", icon: CalendarDays, on: CalendarFilled, href: "/more/calendar" },
      can?.("plays") && { label: "Plays", icon: Zap, on: PlaysFilled, href: "/more/plays" },
      can?.("automations") && { label: "Automations", icon: Workflow, on: AutomationsFilled, href: "/more/automations" },
      can?.("memories") && { label: "Memories", icon: Brain, on: MemoriesFilled, href: "/more/memories" },
      { label: "Computers", icon: Laptop, on: ComputersFilled, href: "/more/computers" },
      showRunners && { label: "Runners", icon: Server, on: RunnersFilled, href: "/more/runners" },
    ]),
    admin: shown([
      showDestinations && { label: "Notification destinations", icon: BellRing, href: "/more/destinations" },
      showExports && { label: "Exports", icon: FileArchive, href: "/more/exports" },
      showInstance && { label: "Backups", icon: DatabaseBackup, href: "/more/backups" },
      showInstance && { label: "Play traces", icon: Activity, href: "/more/play-traces" },
      showAudit && { label: "Audit log", icon: ShieldCheck, href: "/more/audit" },
      showImport && { label: "Import", icon: Import, href: "/more/import" },
      showAccessReview && { label: "Access review", icon: UserCheck, href: "/more/access-review" },
    ]),
  };
};

// The destination the Menu tab stands on, so the bar can wear its glyph.
export const useOpenDestination = (destinations: Destination[]): Destination | undefined => {
  const path = usePathname();
  return destinations.find((d) => path === d.href || path.startsWith(`${d.href}/`));
};
