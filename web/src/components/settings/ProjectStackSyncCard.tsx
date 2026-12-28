import { useState } from "react";
import { Controller } from "react-hook-form";

import type { StackSync } from "@nexul/client-core/stackSync";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { CopyButton } from "@/components/settings/CopyButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { StackSyncPlanPanel } from "@/components/settings/StackSyncPlanPanel";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFetchProjectRepos } from "@/hooks/ProjectHooks";
import { fetchStacksFile, useDeleteStackSync, useFetchStackSync, useSaveStackSync } from "@/hooks/StackSyncHooks";
import { useActionState } from "@/hooks/useActionState";
import { useRecordForm } from "@/hooks/useRecordForm";
import { trackSave } from "@/lib/trackSave";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface StackSyncFields {
  repository: string;
  path: string;
}

interface ProjectStackSyncCardProps {
  projectId: string;
}

const syncState = (s: StackSync | null | undefined) => {
  if (s?.error) return s.error;
  if (!s?.enabled) return "Off";
  if (!s.compared_at) return "Comparing";
  const found = s.differences === 0 ? "No differences" : `${s.differences} ${s.differences === 1 ? "difference" : "differences"}`;
  return `${found}, compared ${formatRelativeTime(s.compared_at)}${s.commit ? ` at ${s.commit.slice(0, 7)}` : ""}`;
};

// The switch and Save both send the fields as they stand.
export const ProjectStackSyncCard = ({ projectId }: ProjectStackSyncCardProps) => {
  const action = useActionState({ permission: "stacks:write", projectId, verb: "compare stacks with a file" });
  const { data: sync } = useFetchStackSync(projectId, action.state !== "hidden");
  const { data: repos } = useFetchProjectRepos(projectId);
  const save = useSaveStackSync(projectId);
  const remove = useDeleteStackSync(projectId);
  const [open, setOpen] = useState(false);
  const names = (repos ?? []).map((r) => `${r.owner}/${r.name}`);
  const form = useRecordForm<StackSyncFields>({
    values: { repository: sync ? `${sync.owner}/${sync.repo}` : names[0] ?? "", path: sync?.path ?? "nexul.yml" },
  });
  if (action.state === "hidden") return null;

  const submit = (enabled: boolean) => {
    const sent = { ...form.getValues() };
    const settle = trackSave(form);
    const [owner = "", repo = ""] = sent.repository.split("/");
    save.mutate({ owner, repo, path: sent.path, enabled }, { onSuccess: () => settle(sent) });
  };

  return (
    <SettingsCard
      id="stack-sync"
      title="Stacks file"
      description="Keeps this project's stacks and hostnames in a file you review in git. A push only compares; nothing changes until someone applies it."
      footer={
        <div className="flex flex-wrap items-center justify-end gap-2">
          {sync && (
            <ActionButton permission="stacks:write" projectId={projectId} verb="forget the stacks file" variant="ghost" size="sm" disabled={remove.isPending} onClick={() => remove.mutate()}>
              Remove
            </ActionButton>
          )}
          <CopyButton label="Copy as a file" value={async () => navigator.clipboard.writeText(await fetchStacksFile(projectId))} />
          <ActionButton permission="stacks:write" projectId={projectId} verb="compare stacks with a file" size="sm" disabled={names.length === 0 || save.isPending} onClick={() => submit(sync?.enabled ?? false)}>
            Save
          </ActionButton>
        </div>
      }
    >
      <form onSubmit={(e) => e.preventDefault()}>
        <SettingsRows>
          <SettingsRow label="Repository" description={names.length === 0 ? "Attach a repository first." : undefined}>
            <Controller
              control={form.control}
              name="repository"
              render={({ field }) => (
                <Select value={field.value} onValueChange={field.onChange} disabled={names.length === 0}>
                  <SelectTrigger aria-label="Repository" className="w-56" onBlur={field.onBlur}>
                    <SelectValue placeholder="Pick a repository" />
                  </SelectTrigger>
                  <SelectContent>
                    {names.map((n) => (
                      <SelectItem key={n} value={n} className="font-mono text-xs">
                        {n}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            />
          </SettingsRow>
          <SettingsRow label="File" description="Read from the default branch." htmlFor="stack-sync-path">
            <Input id="stack-sync-path" {...form.register("path")} className="w-56 font-mono text-xs" />
          </SettingsRow>
          <SettingsRow label="Compare on push" description={<span data-testid="stack-sync-state">{syncState(sync)}</span>}>
            <ActionSwitch
              permission="stacks:write"
              projectId={projectId}
              verb="compare stacks with a file"
              aria-label="Compare on push"
              checked={sync?.enabled ?? false}
              disabled={sync === undefined || names.length === 0 || save.isPending}
              onCheckedChange={submit}
            />
          </SettingsRow>
        </SettingsRows>
      </form>
      {sync?.enabled && !open && (
        <Button variant="outline" size="sm" className="mt-4" onClick={() => setOpen(true)}>
          Show differences
        </Button>
      )}
      {sync?.enabled && open && <div className="mt-5"><StackSyncPlanPanel projectId={projectId} /></div>}
    </SettingsCard>
  );
};
