import { zodResolver } from "@hookform/resolvers/zod";
import { useWatch } from "react-hook-form";

import { holderNamedBy } from "@nexul/client-core/secretReference";

import { errorMessage } from "@/api/client";
import { FormInput } from "@/components/FormInput";
import { SecretReferenceFieldTag } from "@/components/SecretReferenceFieldTag";
import { Button } from "@/components/ui/button";
import { useSetConnectorAppConfig } from "@/hooks/ConnectorsHooks";
import { useRecordForm } from "@/hooks/useRecordForm";
import {
  connectorAppConfigFormSchema,
  type AppConfigStatus,
  type ConnectorAppConfigFormData,
} from "@/models/Connectors";

interface ConnectorAppConfigFormProps {
  connectorId: string;
  onSaved?: () => void;
  // A registered app to edit: its fields start filled, and a blank secret keeps the stored one.
  current?: AppConfigStatus;
}

// OAuth app registration (CN3a), which takes connectors:write; shared by the Settings card and the connector card's "Set up app" dialog.
export const ConnectorAppConfigForm = ({ connectorId, onSaved, current }: ConnectorAppConfigFormProps) => {
  const setAppConfig = useSetConnectorAppConfig();
  const githubApp = connectorId === "github";
  const editing = current?.configured ?? false;

  const form = useRecordForm<ConnectorAppConfigFormData>({
    values: {
      client_id: current?.client_id ?? "",
      client_secret: "",
      base_url: current?.base_url ?? "",
      app_slug: current?.app_slug ?? "",
    },
    resolver: zodResolver(connectorAppConfigFormSchema(githubApp, !editing)),
  });

  const clientId = useWatch({ control: form.control, name: "client_id" });
  const dropsKey = !!current?.private_key_set && clientId.trim() !== current.client_id;

  const onSubmit = async (data: ConnectorAppConfigFormData) => {
    try {
      await setAppConfig.mutateAsync({ id: connectorId, ...data });
      form.reset({ ...data, client_secret: "" });
      onSaved?.();
    } catch (err) {
      const message = errorMessage(err);
      form.setError(holderNamedBy(message, ["client_secret"]) ? "client_secret" : "root", { message });
    }
  };

  return (
    <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
      <FormInput
        control={form.control}
        name="client_id"
        id={`${connectorId}-app-client-id`}
        label="Client ID"
        placeholder={githubApp ? "Iv1.abc123" : ""}
      />
      {dropsKey && (
        <p role="status" className="text-xs text-muted-foreground">
          Another client ID is another App: saving removes the stored private key, and Nexul reads GitHub as the connected
          account until you add the new App's key.
        </p>
      )}
      <FormInput
        control={form.control}
        name="client_secret"
        id={`${connectorId}-app-client-secret`}
        label="Client secret"
        type="password"
        trailing={<SecretReferenceFieldTag control={form.control} name="client_secret" />}
        placeholder={editing ? "Leave blank to keep the current secret" : "••••••••••••••••"}
      />
      {githubApp && (
        <FormInput
          control={form.control}
          name="base_url"
          id={`${connectorId}-app-base-url`}
          label="Base URL (optional)"
          placeholder="https://github.example.com (leave blank for github.com)"
        />
      )}
      {githubApp && (
        <FormInput
          control={form.control}
          name="app_slug"
          id={`${connectorId}-app-slug`}
          label="App slug"
          placeholder="your-app-slug"
        />
      )}
      {form.formState.errors.root && (
        <p role="alert" className="text-sm text-destructive">
          {form.formState.errors.root.message}
        </p>
      )}
      <Button type="submit" loading={form.formState.isSubmitting}>
        Save
      </Button>
    </form>
  );
};
