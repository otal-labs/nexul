import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Switch } from "@/components/ui/switch";
import { useHasInstancePermission } from "@/hooks/AccessHooks";
import { useFetchImageScans, useSetImageScans } from "@/hooks/StackScanHooks";

// Off until someone turns it on, since every machine then gives up disk, memory and bandwidth for it; the text says how much.
export const ImageScansSection = () => {
  const { data, isPending, error } = useFetchImageScans();
  const set = useSetImageScans();
  const canChange = useHasInstancePermission("instance:write");
  return (
    <SettingsCard
      id="image-scans"
      title="Image scans"
      description="Look the images your stacks run up in the public list of known vulnerabilities, once a day and after each deploy. Each stack shows what was found."
      aside={data && <SettingsStatus tone={data.enabled ? "success" : "muted"}>{data.enabled ? "On" : "Off"}</SettingsStatus>}
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && (
        <SettingsRows>
          <SettingsRow
            label="Scan images"
            htmlFor="image-scans-enabled"
            description="Each machine downloads the scanner, Grype, and once a day about 250 MB of list, which takes 4 GB of disk and 10 GB free to refresh. A scan may use 1 GB of memory and one core, and stops for a deploy. No image leaves its machine."
          >
            <Switch id="image-scans-enabled" checked={data.enabled} disabled={!canChange || set.isPending} onCheckedChange={(next) => set.mutate(next)} />
          </SettingsRow>
        </SettingsRows>
      )}
    </SettingsCard>
  );
};
