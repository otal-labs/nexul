import { useState } from "react";
import { Plus, RadarIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { PingURLNotice } from "@/components/stack/PingURLNotice";
import { StackCheckForm } from "@/components/stack/StackCheckForm";
import { StackCheckRow } from "@/components/stack/StackCheckRow";
import { useCreateStackCheck, useFetchStackChecks } from "@/hooks/StackCheckHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";
import { checkFormSchema, checkFormValues, checkInputOf, type CheckFormData } from "@/models/StackCheck";
import { formatClockTime } from "@/utils/TimeUtility";

const DESCRIPTION =
  "Probe a hostname of this stack over HTTPS from the instance, with a warning 21 and 7 days before its certificate expires, or give a job a URL to ping. Three failures in a row tell the stack's watchers once, and open its crash ticket and channel notice when those are on; two passes close it.";

interface StackChecksCardProps {
  stack: Stack;
}

export const StackChecksCard = ({ stack }: StackChecksCardProps) => {
  const { data, isPending, error } = useFetchStackChecks(stack.id);
  const create = useCreateStackCheck(stack.id);
  const answer = useStackActions(stack);
  const { open } = useFormDialog();
  const [pingURL, setPingURL] = useState<string>();
  const hostnames = data?.hostnames ?? [];

  const add = () =>
    void open<CheckFormData>({
      title: "Add a check",
      description: "It starts off; switch it on once it looks right.",
      schema: checkFormSchema(),
      okLabel: "Add check",
      formOptions: { defaultValues: checkFormValues(hostnames) },
      form: <StackCheckForm hostnames={hostnames} onSave={async (form) => setPingURL((await create.mutateAsync(checkInputOf(form, false))).ping_url)} />,
    });

  return (
    <SettingsCard
      id="checks"
      title="Checks"
      icon={RadarIcon}
      description={stack.project_id ? DESCRIPTION : "Needs a project"}
      footer={
        !!stack.project_id && (
          <ActionButton
            permission="stacks:write"
            projectId={stack.project_id}
            answer={answer("stacks:write")}
            verb="change this stack's checks"
            variant="outline"
            size="sm"
            icon={Plus}
            disabled={!data}
            onClick={add}
          >
            Add check
          </ActionButton>
        )
      }
    >
      {data?.paused_since && data.checks.some((c) => c.kind === "http" && c.enabled) && (
        <InlineNotice tone="warning" title={`Alerts on hold since ${formatClockTime(data.paused_since)}`}>
          Most of this instance's hostnames don't answer though their machines are up, so the server itself may be unable to reach them. What still doesn't answer after 10 minutes is reported.
        </InlineNotice>
      )}
      {pingURL && <PingURLNotice url={pingURL} />}
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && data.checks.length === 0 && <EmptyRow flush>No checks yet.</EmptyRow>}
      {data && data.checks.length > 0 && (
        <EnterList className={settingsListClass}>
          {data.checks.map((c) => (
            <StackCheckRow key={c.id} stack={stack} check={c} hostnames={hostnames} onPingURL={setPingURL} />
          ))}
        </EnterList>
      )}
    </SettingsCard>
  );
};
