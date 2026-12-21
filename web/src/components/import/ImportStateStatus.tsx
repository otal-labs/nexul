import { ImportState, importStateLabel } from "@nexul/client-core/imports";

import { SettingsStatus, type SettingsStatusTone } from "@/components/settings/SettingsStatus";

const tone: Record<ImportState, SettingsStatusTone> = {
  scanning: "info",
  ready: "warning",
  importing: "info",
  completed: "success",
  failed: "destructive",
  cancelled: "muted",
};

interface ImportStateStatusProps {
  state: ImportState;
  detail?: string;
}

export const ImportStateStatus = ({ state, detail }: ImportStateStatusProps) => (
  <SettingsStatus tone={tone[state]} detail={detail}>
    {importStateLabel[state]}
  </SettingsStatus>
);
