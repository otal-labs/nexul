import { toast } from "sonner";

import { gitHostKindLabel, type GitHost } from "@nexul/client-core/gitHosts";

import { errorMessage } from "@/api/client";
import { GitHostForm } from "@/components/githosts/GitHostForm";
import { GitHostMark } from "@/components/ProviderMarks";
import { RowActionsMenu, type RowAction } from "@/components/settings/RowActionsMenu";
import { SettingsListRow } from "@/components/settings/SettingsListRow";
import { useCheckGitHost, useDisconnectGitHost, useUpdateGitHost } from "@/hooks/GitHostHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useFormDialog } from "@/hooks/useFormDialog";
import { gitHostFormSchema, gitHostFormValues, gitHostPatchOf, sendsInTheClear, type GitHostFormData, type GitHostPatch } from "@/models/GitHost";
import { countLabel } from "@/utils/CountUtility";

const write = { permission: "git_hosts:write" as const };

export const GitHostRow = ({ host }: { host: GitHost }) => {
  const { open: openForm } = useFormDialog();
  const { open: confirm } = useConfirmationDialog();
  const update = useUpdateGitHost();
  const check = useCheckGitHost();
  const disconnect = useDisconnectGitHost();
  const access = host.access;
  const attached = access?.repositories ?? 0;

  const edit = () =>
    void openForm<GitHostFormData>({
      title: `Change ${host.key}`,
      description: "What you fill in is checked with the host, then replaces what is stored.",
      schema: gitHostFormSchema(true),
      okLabel: "Save",
      formOptions: { defaultValues: gitHostFormValues },
      form: <GitHostForm editing onSave={(data) => update.mutateAsync({ id: host.id, patch: gitHostPatchOf(data) })} />,
    });

  // The form shows its own refusal; a menu item has nowhere to.
  const forget = (patch: GitHostPatch) => update.mutate({ id: host.id, patch }, { onError: (error) => toast.error(errorMessage(error)) });

  const remove = async () => {
    const ok = await confirm({
      title: `Disconnect ${host.key}?`,
      message:
        attached === 0
          ? "Nexul forgets its tokens."
          : `Nexul forgets its tokens. ${countLabel(attached, "attached repository", "attached repositories")} stop deploying and linking until you connect the same address again.`,
      confirmLabel: "Disconnect",
      destructive: true,
    });
    if (ok) disconnect.mutate(host.id);
  };

  const actions: RowAction[] = [
    { label: "Check now", ...write, verb: "check git hosts", disabled: check.isPending, onSelect: () => check.mutate(host.id) },
    { label: "Change tokens", ...write, verb: "change git hosts", onSelect: edit },
    ...(access?.has_clone_token ? [{ label: "Forget the token for builds", ...write, verb: "change git hosts", onSelect: () => forget({ clone_token: "" }) }] : []),
    ...(access?.has_ca_cert ? [{ label: "Forget the certificate", ...write, verb: "change git hosts", onSelect: () => forget({ ca_cert: "" }) }] : []),
    { label: "Disconnect", destructive: true, ...write, verb: "disconnect git hosts", onSelect: () => void remove() },
  ];

  // The warning comes first, where a narrow row never cuts it off. Forgejo's version goes on with the Gitea API it keeps to.
  const facts = [
    sendsInTheClear(host.address) && "Not encrypted",
    gitHostKindLabel[host.kind],
    access?.version.split("+")[0],
    access && `as ${access.account}`,
    access?.has_clone_token && "own token for builds",
  ].filter(Boolean);

  return (
    <SettingsListRow
      lead={<GitHostMark className="size-3.5 text-muted-foreground" />}
      name={
        <a href={host.address} target="_blank" rel="noreferrer" className="truncate font-mono text-row hover:underline" title={host.address}>
          {host.key}
        </a>
      }
      meta={facts.join(" · ")}
      count={access && countLabel(attached, "repository", "repositories")}
      actions={<RowActionsMenu subject={host.key} actions={actions} />}
    />
  );
};
