import { EmptyRow } from "@/components/EmptyRow";
import { ExportRow } from "@/components/export/ExportRow";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import type { Export } from "@nexul/client-core/exports";

interface ExportHistoryCardProps {
  exports: Export[];
}

// The workspace's latest exports, newest first; a file is deleted 24 hours after it's written.
export const ExportHistoryCard = ({ exports }: ExportHistoryCardProps) => (
  <SettingsCard id="export-history" title="Exports" description="Each one is downloadable by whoever started it until it expires.">
    {exports.length === 0 && (
      <EmptyRow flush className="border-t border-border pt-4 text-xs">
        None yet. An export is listed here as soon as it starts.
      </EmptyRow>
    )}
    {exports.length > 0 && (
      <ul className={settingsListClass}>
        {exports.map((e) => (
          <ExportRow key={e.id} item={e} />
        ))}
      </ul>
    )}
  </SettingsCard>
);
