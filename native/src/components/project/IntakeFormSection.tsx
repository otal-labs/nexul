import { View } from "react-native";

import {
  INTAKE_ADDRESS_HINT,
  INTAKE_DEFAULT_TITLE,
  INTAKE_LEAD,
  INTAKE_PROXY_WARNING,
  INTAKE_SWITCH,
  INTAKE_TITLE_HINT,
  type IntakeForm,
} from "@nexul/client-core/intakeForm";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { AddressRow } from "@/components/project/AddressRow";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useFetchIntakeForm, useFetchProxyUntrusted, useSaveIntakeForm } from "@/hooks/IntakeFormHooks";
import { useActionState } from "@/hooks/useActionState";

const PUBLISH = { permission: "tickets:publish", verb: "publish the intake form" } as const;

// Turning it off and on makes a new address, so one that leaked stops filing tickets.
export const IntakeFormSection = ({ projectId }: { projectId: string }) => {
  const { data, error, isPending } = useFetchIntakeForm(projectId, true);
  const publish = useActionState({ ...PUBLISH, projectId });
  const proxyUntrusted = useFetchProxyUntrusted(publish.state === "live").data;
  return (
    <View className="gap-2">
      <Microheader className="px-1">Intake form</Microheader>
      {isPending && <LoadingDisplay message="Loading the intake form" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {proxyUntrusted && (
        <View className="gap-1 rounded-xl border border-warning bg-card px-4 py-3">
          <Text className="text-row font-medium">{INTAKE_PROXY_WARNING.title}</Text>
          <Text className="text-row text-muted-foreground">{INTAKE_PROXY_WARNING.body}</Text>
        </View>
      )}
      {data && <FormCard form={data} projectId={projectId} canPublish={publish.state === "live"} />}
      {publish.state === "locked" && <Text className="px-1 text-row text-muted-foreground">{publish.reason}</Text>}
      <Text className="px-1 text-row text-muted-foreground">{INTAKE_LEAD}</Text>
    </View>
  );
};

const FormCard = ({ form, projectId, canPublish }: { form: IntakeForm; projectId: string; canPublish: boolean }) => {
  const save = useSaveIntakeForm(projectId);
  const title = form.title || INTAKE_DEFAULT_TITLE;
  return (
    <View className="gap-2">
      <View className="overflow-hidden rounded-xl border border-border bg-card">
        <View className="min-h-12 flex-row items-center gap-3 px-4 py-2.5">
          <Text className="min-w-0 flex-1 text-body">{INTAKE_SWITCH}</Text>
          <ActionSwitch
            {...PUBLISH}
            projectId={projectId}
            label={INTAKE_SWITCH}
            value={form.public}
            disabled={save.isPending}
            onValueChange={(on) => save.mutate({ title, public: on })}
          />
        </View>
        {form.url && <AddressRow url={form.url} hint={INTAKE_ADDRESS_HINT} />}
        <View className="gap-2 border-t border-border px-4 py-3">
          <Text className="text-row text-muted-foreground">Title</Text>
          <Input
            key={title}
            accessibilityLabel="Intake form title"
            defaultValue={title}
            maxLength={120}
            editable={canPublish && !save.isPending}
            onEndEditing={(e) => {
              const next = e.nativeEvent.text.trim();
              if (next && next !== title) save.mutate({ title: next, public: form.public });
            }}
          />
          <Text className="text-row text-muted-foreground">{INTAKE_TITLE_HINT}</Text>
        </View>
      </View>
      {save.error && <ErrorDisplay error={save.error} className="px-1" />}
    </View>
  );
};
