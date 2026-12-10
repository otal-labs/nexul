import { BookOpenIcon } from "lucide-react";

import { EnterList } from "@/components/EnterList";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { StackRunbookRow } from "@/components/stack/StackRunbookRow";
import type { StackWithBranches } from "@/models/Stack";

interface StackRunbooksSectionProps {
  stack: StackWithBranches;
}

// Overview shows the runbooks only when the viewer can open one: a stack without any, to them, has no card at all.
export const StackRunbooksSection = ({ stack }: StackRunbooksSectionProps) => {
  const runbooks = stack.runbooks ?? [];
  return (
    runbooks.length > 0 && (
      <SettingsCard id="runbooks" title="Runbooks" icon={BookOpenIcon} description="The team's steps for this stack. Read them before acting on a crash.">
        <EnterList className={settingsListClass}>
          {runbooks.map((runbook) => (
            <StackRunbookRow key={runbook.doc_id} runbook={runbook} />
          ))}
        </EnterList>
      </SettingsCard>
    )
  );
};
