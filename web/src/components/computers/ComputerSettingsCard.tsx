import { HarnessProviderMark } from "@/components/model/HarnessProviderMark";
import { ComputerLabels } from "@/components/settings/ComputerLabels";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { useShowSessions, useUpdateComputerSettings } from "@/hooks/PairingHooks";
import { cn } from "@/lib/utils";
import { computerModelName } from "@/models/ModelPick";
import { providerSetupLines, RUNS_AT_ONCE_CHOICES, type Computer, type ComputerSetup } from "@/models/Pairing";

const NO_FOLDER = "__none__";

interface SwitchRowProps {
  label: string;
  description: string;
  checked: boolean;
  disabled: boolean;
  onChange: (on: boolean) => void;
}

// One on/off setting of a computer; it saves the moment it is flipped.
const SwitchRow = ({ label, description, checked, disabled, onChange }: SwitchRowProps) => (
  <SettingsRow label={label} description={description} compact className="last:pb-4">
    <Switch aria-label={label} checked={checked} disabled={disabled} onCheckedChange={onChange} />
  </SettingsRow>
);

interface ComputerSettingsCardProps {
  computer: Computer;
  setup: ComputerSetup | undefined;
}

// What its owner lets the computer do and how much: five switches that save at once, runs at once (ADR 0166, the only
// limit on how much runs), the model each confirmed provider runs on (picked in the Set up step), where chats outside a
// project run, and labels.
export const ComputerSettingsCard = ({ computer, setup }: ComputerSettingsCardProps) => {
  const update = useUpdateComputerSettings(computer.id);
  // Their own saves, so changing one never disables the switches.
  const runs = useUpdateComputerSettings(computer.id);
  const chat = useUpdateComputerSettings(computer.id);
  const showing = useShowSessions(computer.id);
  const models = setup ? providerSetupLines(setup).filter((l) => l.state === "confirmed") : [];
  const folders = computer.facts?.projects ?? [];
  const folder = folders.find((p) => p.id === computer.chat_project_id);

  return (
    <div className="@container divide-y divide-border rounded-lg border border-border px-4">
      <SwitchRow
        label="Plays you start"
        description="Runs pressed from a ticket, doc or chat"
        checked={!computer.plays_off}
        disabled={update.isPending}
        onChange={(on) => update.mutate({ plays_off: !on })}
      />
      <SwitchRow
        label="Auto plays"
        description="Runs that start by themselves"
        checked={!computer.auto_plays_off}
        disabled={update.isPending}
        onChange={(on) => update.mutate({ auto_plays_off: !on })}
      />
      <SwitchRow
        label="Skip when out of usage"
        description="Runs go to your next computer until its limit resets"
        checked={computer.skip_when_spent ?? false}
        disabled={update.isPending}
        onChange={(on) => update.mutate({ skip_when_spent: on })}
      />
      <SwitchRow
        label="Terminal"
        description="Run commands and open a shell here from Nexul"
        checked={computer.shell_enabled}
        disabled={update.isPending}
        onChange={(on) => update.mutate({ shell_enabled: on })}
      />
      <SwitchRow
        label="Show my sessions to my team"
        description="Teammates who can open a session's project see its state and title, often the first message you typed in T3 Code"
        checked={computer.show_sessions ?? false}
        disabled={showing.isPending}
        onChange={(on) => showing.mutate(on)}
      />
      <SettingsRow label="Runs at once" description="How many runs this computer takes together" compact className="last:pb-4">
        <Select value={String(computer.runs_at_once)} onValueChange={(v) => runs.mutate({ runs_at_once: Number(v) })}>
          <SelectTrigger aria-label={`Runs at once on ${computer.name}`} className="ml-auto h-8 w-24 font-mono text-xs tabular-nums">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {RUNS_AT_ONCE_CHOICES.map((n) => (
              <SelectItem key={n} value={n} className="font-mono text-xs tabular-nums">
                {n}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </SettingsRow>
      {setup && models.length > 0 && (
        <SettingsRow label="Models" stacked className="last:pb-4">
          <ul className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
            {models.map((line) => (
              <li key={line.provider} className="flex items-center gap-1.5" title={`${line.name} · ${computerModelName(computer, setup, line.provider)}`}>
                <HarnessProviderMark driver={line.provider} />
                <span className="sr-only">{line.name}</span>
                <span className="font-mono text-xs">{computerModelName(computer, setup, line.provider)}</span>
              </li>
            ))}
          </ul>
        </SettingsRow>
      )}
      <SettingsRow label="Chat folder" description="Where chats outside a project run" compact className="last:pb-4">
        <Select value={computer.chat_project_id || NO_FOLDER} onValueChange={(v) => chat.mutate({ chat_project_id: v === NO_FOLDER ? "" : v })}>
          <SelectTrigger aria-label={`Chat folder on ${computer.name}`} title={folder?.path} className="h-8 w-full text-xs">
            {/* The list shows each folder's path; the button shows the name alone, so a long path never overflows it. */}
            <SelectValue>
              <span className={cn("min-w-0 truncate", !folder && "text-muted-foreground")}>{folder?.title ?? (computer.chat_project_id ? "Not found" : "None")}</span>
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={NO_FOLDER} className="text-xs text-muted-foreground">
              None
            </SelectItem>
            {folders.map((p) => (
              <SelectItem key={p.id} value={p.id} className="text-xs">
                {p.title} <span className="font-mono text-muted-foreground">{p.path}</span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </SettingsRow>
      <SettingsRow label="Labels" description="What a play's needs match" compact className="last:pb-4">
        <ComputerLabels computer={computer} />
      </SettingsRow>
    </div>
  );
};
