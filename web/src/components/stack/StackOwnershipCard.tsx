import { FolderIcon, ServerIcon, UserCheckIcon, UsersIcon, XIcon } from "lucide-react";

import { roleRotaLabel, ruleMatch, ruleOwnerLabel, type Ownership } from "@nexul/client-core/stackOwnership";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { EmptyRow } from "@/components/EmptyRow";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows, settingsListClass } from "@/components/settings/SettingsRow";
import { StackCodeOwnersFile } from "@/components/stack/StackCodeOwnersFile";
import { StackOwnerPicker } from "@/components/stack/StackOwnerPicker";
import { StackOwnerRuleForm } from "@/components/stack/StackOwnerRuleForm";
import { useFetchStackOwnership, useUpdateStackOwnership } from "@/hooks/StackHooks";
import { useActionState } from "@/hooks/useActionState";
import { useStackActions } from "@/hooks/useStackActions";
import type { StackWithBranches } from "@/models/Stack";

interface StackOwnershipCardProps {
  stack: StackWithBranches;
}

const ruleIcon = { Service: ServerIcon, Path: FolderIcon, Team: UsersIcon };

// Every change saves at once, like the alert switches beside it; the server checks each person may open the project.
export const StackOwnershipCard = ({ stack }: StackOwnershipCardProps) => {
  const projectId = stack.project_id;
  const answer = useStackActions(stack);
  const { data: view } = useFetchStackOwnership(stack.id, !!projectId);
  const update = useUpdateStackOwnership(stack.id);
  const gate = { permission: "stacks:write" as const, projectId: projectId || undefined, answer: answer("stacks:write"), verb: "change who this stack's tickets go to" };
  const repository = stack.build_source?.repo_owner && stack.build_source.repo_name ? `${stack.build_source.repo_owner}/${stack.build_source.repo_name}` : "";
  const action = useActionState(gate).state;
  const disabled = !view || update.isPending || action !== "live";

  const save = (change: Partial<Ownership>) => view && update.mutate({ owner: view.owner, owner_role: view.owner_role ?? "", rules: view.rules, codeowners: view.codeowners, ...change });

  return (
    <SettingsCard
      id="ownership"
      title="Ownership"
      icon={UserCheckIcon}
      description={
        projectId
          ? "Who a new crash or error ticket goes to as developer: the last matching rule, then CODEOWNERS, then the owner. It grants no access, and filing starts no auto play."
          : "Needs a project"
      }
      footer={projectId && action !== "hidden" && <StackOwnerRuleForm projectId={projectId} gate={gate} disabled={disabled} onAdd={(rule) => view && save({ rules: [...view.rules, rule] })} />}
    >
      {projectId && (
        <>
          <SettingsRows>
            <SettingsRow label="Owner" description={view?.owner_role ? roleRotaLabel(view.roles, view.owner_role) : "When no rule and no CODEOWNERS line names anyone"} htmlFor="stack-owner">
              <StackOwnerPicker id="stack-owner" projectId={projectId} value={{ owner: view?.owner ?? "", role: view?.owner_role ?? "" }} rotas={view?.roles} onChange={({ owner, role }) => save({ owner, owner_role: role })} disabled={disabled} aria-label="Stack owner" />
            </SettingsRow>
            <SettingsRow label="CODEOWNERS" description={repository ? `Read ${repository}'s CODEOWNERS for an error's file` : "Needs a repository to build from"}>
              <ActionSwitch
                {...gate}
                checked={!!view?.codeowners}
                disabled={disabled || !repository}
                onCheckedChange={(codeowners) => save({ codeowners })}
                aria-label="Read the repository's CODEOWNERS"
              />
            </SettingsRow>
          </SettingsRows>
          {view?.codeowners_file && (
            <div className="pt-4">
              <StackCodeOwnersFile file={view.codeowners_file} />
            </div>
          )}
          <div className="pt-4">
            <p className="pb-1 text-sm font-medium text-foreground">Rules</p>
            {view?.rules.length === 0 && <EmptyRow flush>No rules yet.</EmptyRow>}
            {!!view?.rules.length && (
              <ul className={settingsListClass} aria-label="Owner rules">
                {view.rules.map((rule, i) => {
                  const { kind, match } = ruleMatch(rule);
                  const Icon = ruleIcon[kind];
                  return (
                    <li key={`${match}-${rule.owner ?? rule.role}-${i}`} className="flex min-w-0 items-center gap-3 py-1.5">
                      <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
                      <span className="min-w-0 flex-1 truncate text-sm">
                        <span className="text-muted-foreground">{kind} </span>
                        <span className="font-mono">{match}</span>
                        <span className="text-muted-foreground"> → </span>
                        {ruleOwnerLabel(rule, view.roles)}
                      </span>
                      <ActionButton
                        {...gate}
                        size="icon"
                        className="size-8"
                        variant="ghost"
                        icon={XIcon}
                        aria-label={`Remove the rule for ${match}`}
                        disabled={disabled}
                        onClick={() => save({ rules: view.rules.filter((_, j) => j !== i) })}
                      />
                    </li>
                  );
                })}
              </ul>
            )}
          </div>
        </>
      )}
    </SettingsCard>
  );
};
