import { errorMessage } from "@/api/client";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useTryRunRules } from "@/hooks/RunRuleHooks";
import type { RunRuleTry } from "@/models/RunRule";

// What a run would hear for the command typed above it: the rule that refuses it, or that none does.
export const RunRuleTryLine = ({ input }: { input: RunRuleTry }) => {
  const { data, error } = useTryRunRules(input);
  if (input.command.trim() === "") return <p className="min-h-5 text-xs text-muted-foreground">Nothing runs: this only checks it against the rules.</p>;
  return (
    <p className="flex min-h-5 min-w-0 text-xs" role="status">
      {error && <SettingsStatus tone="warning">{errorMessage(error)}</SettingsStatus>}
      {!error && data?.refused_by && (
        <SettingsStatus tone="destructive" detail={data.refused_by.pattern}>
          {data.only_if_there ? "Refused where that file exists" : "Refused"}
        </SettingsStatus>
      )}
      {!error && data && !data.refused_by && <SettingsStatus tone="success">No rule refuses it</SettingsStatus>}
    </p>
  );
};
