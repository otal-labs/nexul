import { Controller, useForm } from "react-hook-form";

import type { DocsMirror } from "@nexul/client-core/docsMirror";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useDeleteDocsMirror, useFetchDocsMirror, useSaveDocsMirror, useSyncDocsMirror } from "@/hooks/DocsMirrorHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFetchProjectRepos } from "@/hooks/ProjectHooks";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface DocsMirrorFields {
  repository: string;
  path: string;
}

interface ProjectDocsMirrorCardProps {
  projectId: string;
}

const pushState = (m: DocsMirror | null | undefined) => {
  if (!m?.enabled) return "Off";
  if (m.error) return `Last push failed: ${m.error}`;
  if (!m.pushed_at) return "Waiting for the first push";
  return `Pushed ${m.pushed_docs} ${m.pushed_docs === 1 ? "doc" : "docs"} to ${m.branch} ${formatRelativeTime(m.pushed_at)}`;
};

// The switch and Save both send the fields as they stand.
export const ProjectDocsMirrorCard = ({ projectId }: ProjectDocsMirrorCardProps) => {
  const action = useActionState({ permission: "docs:publish", projectId, verb: "mirror docs to git" });
  const { data: mirror } = useFetchDocsMirror(projectId, action.state !== "hidden");
  const { data: repos } = useFetchProjectRepos(projectId);
  const save = useSaveDocsMirror(projectId);
  const sync = useSyncDocsMirror(projectId);
  const remove = useDeleteDocsMirror(projectId);
  const names = (repos ?? []).map((r) => `${r.owner}/${r.name}`);
  const form = useForm<DocsMirrorFields>({
    values: { repository: mirror?.repository ?? names[0] ?? "", path: mirror?.path ?? "docs/nexul" },
    resetOptions: { keepDirtyValues: true },
  });
  if (action.state === "hidden") return null;

  const submit = (enabled: boolean) => {
    const sent = { ...form.getValues() };
    save.mutate({ ...sent, enabled }, {
      onSuccess: () => {
        // A field typed in since stays unsaved.
        for (const name of ["repository", "path"] as const) {
          if (form.getValues(name) === sent[name]) form.resetField(name, { defaultValue: sent[name] });
        }
      },
    });
  };

  return (
    <SettingsCard
      id="docs-mirror"
      title="Docs in git"
      description="Writes this project's docs as markdown files to a branch of one of its repositories, for a pull request. Only docs every docs reader may open go, and edits in git are overwritten."
      footer={
        <div className="flex flex-wrap items-center justify-end gap-2">
          {mirror && (
            <ActionButton permission="docs:publish" projectId={projectId} verb="stop mirroring docs" variant="ghost" size="sm" disabled={remove.isPending} onClick={() => remove.mutate()}>
              Remove
            </ActionButton>
          )}
          {mirror?.enabled && (
            <ActionButton permission="docs:publish" projectId={projectId} verb="push docs" variant="outline" size="sm" disabled={sync.isPending} onClick={() => sync.mutate()}>
              Push now
            </ActionButton>
          )}
          <ActionButton permission="docs:publish" projectId={projectId} verb="mirror docs to git" size="sm" disabled={names.length === 0 || save.isPending} onClick={() => submit(mirror?.enabled ?? false)}>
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
          <SettingsRow label="Folder" description="Replaced on every push." htmlFor="docs-mirror-path">
            <Input id="docs-mirror-path" {...form.register("path")} className="w-56 font-mono text-xs" />
          </SettingsRow>
          <SettingsRow
            label="Mirror docs"
            description={
              <>
                <span className="block">
                  Everyone who can read the repository reads these docs, the public too if it is public. A doc that later stops qualifying leaves the branch but stays in merged pull requests, clones and old commits.
                </span>
                <span className="block" data-testid="docs-mirror-state">{pushState(mirror)}</span>
              </>
            }
          >
            <ActionSwitch
              permission="docs:publish"
              projectId={projectId}
              verb="mirror docs to git"
              aria-label="Mirror docs"
              checked={mirror?.enabled ?? false}
              disabled={mirror === undefined || names.length === 0 || save.isPending}
              onCheckedChange={submit}
            />
          </SettingsRow>
        </SettingsRows>
      </form>
    </SettingsCard>
  );
};
