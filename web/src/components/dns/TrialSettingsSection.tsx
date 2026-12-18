import { SettingsCard } from "@/components/settings/SettingsCard";
import { Switch } from "@/components/ui/switch";
import { useFetchTrialSettings, useSetTrialSettings } from "@/hooks/DnsHooks";
import { useActionState } from "@/hooks/useActionState";

const windows = [30, 60, 120, 300, 600, 900];

const label = (s: number) => (s < 60 ? `${s} seconds` : `${s / 60} min`);

// Off by default: with it off, gateways and exposures apply at once, as they always did.
export const TrialSettingsSection = () => {
  const { data } = useFetchTrialSettings();
  const set = useSetTrialSettings();
  const action = useActionState({ permission: "instance:write", verb: "change trials" });
  const locked = action.state !== "live" || !data || set.isPending;
  const windowSeconds = data?.window_seconds ?? 60;

  return (
    <SettingsCard
      id="trials"
      title="Changes on trial"
      description="New gateways and exposures, yours or an agent's, are removed unless a person keeps them in time."
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 pt-1.5">
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          <Switch
            aria-label="Changes on trial"
            checked={data?.enabled ?? false}
            disabled={locked}
            onCheckedChange={(on) => set.mutate({ enabled: on, window_seconds: windowSeconds })}
          />
          {data?.enabled ? "On" : "Off"}
        </label>
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          Keep within
          <select
            aria-label="Time to keep a change"
            className="rounded-md border border-border bg-background px-2 py-1 text-xs text-foreground pointer-coarse:h-11"
            value={windowSeconds}
            disabled={locked}
            onChange={(e) => set.mutate({ enabled: data?.enabled ?? false, window_seconds: Number(e.target.value) })}
          >
            {windows.map((s) => (
              <option key={s} value={s}>
                {label(s)}
              </option>
            ))}
          </select>
        </label>
      </div>
    </SettingsCard>
  );
};
