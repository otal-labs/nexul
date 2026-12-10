import { ActionButton } from "@/components/action/ActionButton";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { TestMailForm } from "@/components/settings/TestMailForm";
import { Switch } from "@/components/ui/switch";
import { useFetchEmailSettings, useSetMailOn } from "@/hooks/EmailHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFormDialog } from "@/hooks/useFormDialog";
import { MailAddressFormSchema, type MailAddressFormData } from "@/models/Email";
import { formatRelativeTime } from "@/utils/TimeUtility";

// The SMTP server stored, mail still waits for this switch; Send test works either way, so it can be checked first.
export const EmailConnectorControls = () => {
  const { data } = useFetchEmailSettings();
  const setOn = useSetMailOn();
  const action = useActionState({ permission: "connectors:write", verb: "turn mail on" });
  const { open } = useFormDialog();

  const sendTest = () =>
    void open<MailAddressFormData>({
      title: "Send a test mail",
      description: "Through the SMTP server above, whether mail is on or off.",
      schema: MailAddressFormSchema,
      okLabel: "Send",
      form: <TestMailForm />,
      formOptions: { defaultValues: { to: "" } },
    });

  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 pt-1.5">
      <label className="flex items-center gap-2 text-xs text-muted-foreground">
        <Switch
          aria-label="Send mail"
          checked={data?.enabled ?? false}
          disabled={action.state !== "live" || !data || setOn.isPending}
          onCheckedChange={(on) => setOn.mutate(on)}
        />
        {data?.enabled ? "Mail is on" : "Mail is off"}
      </label>
      <ActionButton permission="connectors:write" verb="send a test mail" size="sm" variant="outline" onClick={sendTest}>
        Send test
      </ActionButton>
      {data?.last_error && (
        <SettingsStatus tone="destructive" detail={data.last_error}>
          {`Last mail failed${data.last_error_at ? ` ${formatRelativeTime(data.last_error_at)}` : ""}`}
        </SettingsStatus>
      )}
    </div>
  );
};
