import { ConnectorAppEditDialog } from "@/components/settings/ConnectorAppEditDialog";
import { GitHubAppKeyDialog } from "@/components/settings/GitHubAppKeyDialog";
import { ActionButton } from "@/components/action/ActionButton";
import { useRemovePrivateKey } from "@/hooks/ConnectorsHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import type { AppConfigStatus } from "@/models/Connectors";

interface GitHubAppActionsProps {
  app: AppConfigStatus;
}

// The registered App's footer: its private key, added, replaced or removed, beside Edit.
export const GitHubAppActions = ({ app }: GitHubAppActionsProps) => {
  const removeKey = useRemovePrivateKey();
  const { open: confirm } = useConfirmationDialog();

  const remove = async () => {
    const ok = await confirm({
      title: "Remove the private key?",
      message:
        "Nexul goes back to reading GitHub as the connected account: every workspace lists what that account can open, and installations on accounts it cannot open stop listing. Making a service from a template repository stops. If the App has Administration, machines clone only with a token GitHub limits to one repository, and a build stops when GitHub won't give one.",
      confirmLabel: "Remove",
      destructive: true,
    });
    if (ok) removeKey.mutate("github");
  };

  return (
    <div className="ml-auto flex flex-wrap items-center gap-2">
      {app.private_key_set && (
        <ActionButton
          permission="connectors:write"
          verb="change the GitHub App's key"
          variant="ghost"
          size="sm"
          className="text-muted-foreground"
          liveClassName="hover:text-destructive"
          loading={removeKey.isPending}
          onClick={() => void remove()}
        >
          Remove key
        </ActionButton>
      )}
      <GitHubAppKeyDialog replacing={!!app.private_key_set} />
      <ConnectorAppEditDialog connectorId="github" current={app} />
    </div>
  );
};
