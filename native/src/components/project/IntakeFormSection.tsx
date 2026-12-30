import { useState } from "react";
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
import { Skeleton } from "@/components/Skeleton";
import { Well } from "@/components/Well";
import { AddressRow } from "@/components/project/AddressRow";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useFetchIntakeForm, useFetchProxyUntrusted, useSaveIntakeForm } from "@/hooks/IntakeFormHooks";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";

const PUBLISH = { permission: "tickets:publish", verb: "publish the intake form" } as const;

// Turning it off and on makes a new address, so one that leaked stops filing tickets.
export const IntakeFormSection = ({ projectId }: { projectId: string }) => {
  const { data, error, isPending } = useFetchIntakeForm(projectId);
  const publish = useActionState({ ...PUBLISH, projectId });
  const proxyUntrusted = useFetchProxyUntrusted(publish.state === "live").data;
  return (
    <View className="gap-2">
      {proxyUntrusted && (
        <View className="gap-0.5 rounded-xl bg-warning-mark/15 px-4 py-3">
          <Text className="text-label font-medium">{INTAKE_PROXY_WARNING.title}</Text>
          <Text className="text-row text-soft-foreground">{INTAKE_PROXY_WARNING.body}</Text>
        </View>
      )}
      <Well title="Intake form">
        {isPending && <Skeleton message="Loading the intake form" rows={2} className="px-4" />}
        {error && !data && <ErrorDisplay error={error} className="px-4 pb-3" />}
        {data && <FormFields form={data} projectId={projectId} canPublish={publish.state === "live"} />}
      </Well>
      {publish.state === "locked" && <Text className="px-4 text-row text-muted-foreground">{publish.reason}</Text>}
      <Text className="px-4 text-row text-muted-foreground">{INTAKE_LEAD}</Text>
    </View>
  );
};

const FormFields = ({ form, projectId, canPublish }: { form: IntakeForm; projectId: string; canPublish: boolean }) => {
  const save = useSaveIntakeForm(projectId);
  const title = form.title || INTAKE_DEFAULT_TITLE;
  // An emptied title is refused, so the field is drawn again with the saved one.
  const [emptied, setEmptied] = useState(0);
  return (
    <>
      <View className="min-h-12 flex-row items-center gap-3 px-4 py-2">
        <Text className="min-w-0 flex-1 text-body font-medium">{INTAKE_SWITCH}</Text>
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
      <View className="gap-2 px-4 pb-3 pt-1">
        <Text className="text-label text-muted-foreground">Title</Text>
        <Input
          key={`${title}-${emptied}`}
          accessibilityLabel="Intake form title"
          defaultValue={title}
          maxLength={120}
          editable={canPublish && !save.isPending}
          onEndEditing={(e) => {
            const next = e.nativeEvent.text.trim();
            setEmptied((n) => (next ? 0 : n + 1));
            if (next && next !== title) save.mutate({ title: next, public: form.public });
          }}
        />
        <Text className={cn("text-row", emptied > 0 ? "text-destructive" : "text-muted-foreground")}>{emptied > 0 ? "Give the form a title" : INTAKE_TITLE_HINT}</Text>
      </View>
      {save.error && <ErrorDisplay error={save.error} className="px-4 pb-3" />}
    </>
  );
};
