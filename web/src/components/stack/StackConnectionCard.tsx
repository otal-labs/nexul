import { Cable, Eye, EyeOff, Plug } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { CopyButton } from "@/components/settings/CopyButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { ConnectAppForm } from "@/components/stack/ConnectAppForm";
import { useConnectDatabase, useDatabaseConnection } from "@/hooks/StackDatabaseHooks";
import { useFetchStacks } from "@/hooks/StackHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";
import { type ConnectForm, connectSchema, type StackDatabase } from "@/models/StackDatabase";

const Address = ({ value }: { value: string }) => (
  <div className="flex items-center gap-2">
    <p className="min-w-0 flex-1 rounded-md bg-surface-2 px-2.5 py-1.5 font-mono text-xs break-all ring-1 ring-border">{value}</p>
    <CopyButton value={value} label="Copy" />
  </div>
);

interface StackConnectionCardProps {
  stack: Stack;
  database: StackDatabase;
}

// The connection string, shown on a press to whoever may change the stack, and the one step that hands it to an app.
export const StackConnectionCard = ({ stack, database }: StackConnectionCardProps) => {
  const [shown, setShown] = useState(false);
  const { data, error } = useDatabaseConnection(stack.id, shown);
  const { data: stacks = [] } = useFetchStacks(stack.project_id || undefined);
  const connect = useConnectDatabase(stack.id);
  const answer = useStackActions(stack);
  const { open } = useFormDialog();
  const gate = { projectId: stack.project_id || undefined, answer: answer("stacks:write") };
  const apps = stacks.filter((s) => s.id !== stack.id && !s.derived_from && s.machine === stack.machine);

  const onConnect = async (form: ConnectForm) => {
    const made = await connect.mutateAsync(form);
    const app = apps.find((s) => s.id === made.stack_id)?.name ?? "the app";
    toast.success(`${made.variable} is set. Deploy ${app} to use it.`);
  };

  const pick = () =>
    void open<ConnectForm>({
      title: "Connect an app",
      description: `Puts the connection string in the app's environment, and ${stack.name} on the app's network. If it is not on it yet, ${stack.name} is deployed now and its connections end for a moment.`,
      schema: connectSchema,
      okLabel: "Connect",
      formOptions: { defaultValues: { stack_id: "", variable: "DATABASE_URL", replace: false } },
      form: <ConnectAppForm apps={apps} onSave={onConnect} />,
    });

  return (
    <SettingsCard
      id="connection"
      title="Connection"
      icon={Cable}
      description="The string an app reaches the database with. It holds the password."
      footer={
        <>
          <ActionButton {...gate} permission="stacks:write" verb="read this stack's secret values" type="button" variant="outline" size="sm" icon={shown ? EyeOff : Eye} onClick={() => setShown(!shown)}>
            {shown ? "Hide" : "Show"}
          </ActionButton>
          <ActionButton {...gate} permission={["stacks:write", "deploys:write"]} answer={answer("stacks:write", "deploys:write")} verb="connect an app" type="button" variant="outline" size="sm" icon={Plug} onClick={pick}>
            Connect an app
          </ActionButton>
        </>
      }
    >
      {shown && error && <ErrorDisplay error={error} />}
      {shown && data && (
        <SettingsRows>
          <SettingsRow stacked label="From containers on the same machine" description={`They have to be on the network ${data.network}.`}>
            <Address value={data.inside} />
          </SettingsRow>
          {data.outside && (
            <SettingsRow stacked label="From outside the machine" description={`Put the address you reach ${data.machine} at in place of MACHINE_ADDRESS. The connection is not encrypted by itself.`}>
              <Address value={data.outside} />
            </SettingsRow>
          )}
          {!data.outside && <SettingsRow label="From outside the machine" description="Closed. Set HOST_PORT in the stack's environment and deploy to open it." />}
          {data.from_manager && (
            <InlineNotice tone="info" title="Part of it is in a secrets manager">
              {`Put the value of ${data.from_manager.join(" and ")} where its name stands.`}
            </InlineNotice>
          )}
        </SettingsRows>
      )}
      {!shown && <p className="text-sm text-muted-foreground">{`Hidden. ${database.title} asks for the user and password in the stack's environment.`}</p>}
    </SettingsCard>
  );
};
