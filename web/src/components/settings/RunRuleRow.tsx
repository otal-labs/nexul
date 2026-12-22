import { Trash2Icon } from "lucide-react";

import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { SettingsListRow } from "@/components/settings/SettingsListRow";
import { useRemoveRunRule } from "@/hooks/RunRuleHooks";
import { runRuleKindLabel, type RunRule } from "@/models/RunRule";

interface RunRuleRowProps {
  rule: RunRule;
  /** The project the rule holds; left out, it holds every one. */
  projectName?: string | undefined;
}

export const RunRuleRow = ({ rule, projectName }: RunRuleRowProps) => {
  const remove = useRemoveRunRule();
  return (
    <SettingsListRow
      name={
        <span className="truncate font-mono text-row" title={rule.pattern}>
          {rule.pattern}
        </span>
      }
      meta={`${runRuleKindLabel[rule.kind]} · ${projectName ?? "Every project"}`}
      showActions
      actions={
        <ConfirmDestroyButton
          icon={Trash2Icon}
          idleLabel={`Remove ${rule.pattern}`}
          confirmLabel="Remove"
          gate={{ permission: "plays:rules", verb: "change the rules for agents" }}
          loading={remove.isPending}
          onConfirm={() => remove.mutate(rule.id)}
        />
      }
    />
  );
};
