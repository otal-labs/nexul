import { BackupRow } from "@/components/backups/BackupRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { useBackups } from "@/hooks/BackupHooks";

// The bucket's backups, newest first, as hairline rows straight on the card.
export const BackupsFeed = () => {
  const { data, isPending, error } = useBackups();
  return (
    <section aria-label="Backups in the bucket" className="mt-4">
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && data.items.length === 0 && <SettingsHint className="border-t border-border pt-3">No backups yet. Back up now takes the first one.</SettingsHint>}
      {data && data.items.length > 0 && (
        <ul className={settingsListClass}>
          {data.items.map((backup) => (
            <BackupRow key={backup.id} backup={backup} />
          ))}
        </ul>
      )}
      {data && data.has_more && <SettingsHint className="pt-3">{`The newest ${data.items.length} of ${data.total}.`}</SettingsHint>}
    </section>
  );
};
