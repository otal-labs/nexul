import { GitBranch, Plus } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { GitHostForm } from "@/components/githosts/GitHostForm";
import { GitHostRow } from "@/components/githosts/GitHostRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { useConnectGitHost, useFetchGitHosts } from "@/hooks/GitHostHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { gitHostFormSchema, gitHostFormValues, type GitHostFormData } from "@/models/GitHost";

export const GitHostsSection = () => {
  const { data: hosts, isPending, error } = useFetchGitHosts();
  const connect = useConnectGitHost();
  const { open } = useFormDialog();

  const add = () =>
    void open<GitHostFormData>({
      title: "Connect a git host",
      description: "Gitea or Forgejo. Everyone who can create projects here sees the repositories this account administers.",
      schema: gitHostFormSchema(false),
      okLabel: "Connect",
      formOptions: { defaultValues: gitHostFormValues },
      form: <GitHostForm onSave={(data) => connect.mutateAsync(data)} />,
    });

  return (
    <SettingsCard
      id="git-hosts"
      title="Git hosts"
      description="Your own Gitea or Forgejo, beside GitHub. This workspace's projects attach its repositories and deploy from them."
      icon={GitBranch}
      footer={
        <ActionButton permission="git_hosts:write" verb="connect git hosts" variant="outline" icon={Plus} onClick={add}>
          Connect host
        </ActionButton>
      }
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {hosts && hosts.length === 0 && <EmptyRow flush>GitHub is the only host. Connect yours to deploy from it.</EmptyRow>}
      {hosts && hosts.length > 0 && (
        <EnterList className={settingsListClass}>
          {hosts.map((host) => (
            <GitHostRow key={host.id} host={host} />
          ))}
        </EnterList>
      )}
    </SettingsCard>
  );
};
