import { ActionButton } from "@/components/action/ActionButton";
import { InboundMailForm } from "@/components/settings/InboundMailForm";
import { Switch } from "@/components/ui/switch";
import { useFetchEmailSettings, useSetInbound } from "@/hooks/EmailHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFormDialog } from "@/hooks/useFormDialog";
import { InboundMailFormSchema, type InboundMailFormData } from "@/models/Email";

// Inbound mail needs no SMTP server, so it sits beside the outgoing controls rather than under them.
export const InboundMailControls = () => {
  const { data } = useFetchEmailSettings();
  const setInbound = useSetInbound();
  const action = useActionState({ permission: "connectors:write", verb: "turn inbound mail on" });
  const { open } = useFormDialog();
  const ready = !!data?.inbound_address && !!data.inbound_secret_set;

  const setUp = () =>
    void open<InboundMailFormData>({
      title: "Inbound mail",
      description: "A relay such as a Cloudflare Email Worker posts each mail to /api/inbound-email, signed with this secret.",
      schema: InboundMailFormSchema,
      okLabel: "Save",
      form: <InboundMailForm secretSet={data?.inbound_secret_set ?? false} />,
      formOptions: { defaultValues: { address: data?.inbound_address ?? "", secret: "" } },
    });

  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 pt-1.5">
      <label className="flex items-center gap-2 text-xs text-muted-foreground">
        <Switch
          aria-label="Receive mail"
          checked={data?.inbound_enabled ?? false}
          disabled={action.state !== "live" || !ready || setInbound.isPending}
          onCheckedChange={(on) => setInbound.mutate({ inbound_enabled: on })}
        />
        {data?.inbound_enabled ? "Inbound mail is on" : "Inbound mail is off"}
      </label>
      <label className="flex items-center gap-2 text-xs text-muted-foreground">
        <Switch
          aria-label="Take replies"
          checked={data?.replies_enabled ?? false}
          disabled={action.state !== "live" || !data?.inbound_enabled || setInbound.isPending}
          onCheckedChange={(on) => setInbound.mutate({ replies_enabled: on })}
        />
        {data?.replies_enabled ? "Replies post as comments" : "Replies by email are off"}
      </label>
      <ActionButton permission="connectors:write" verb="set up inbound mail" size="sm" variant="outline" onClick={setUp}>
        {ready ? "Change inbound" : "Set up inbound"}
      </ActionButton>
      {data?.inbound_address && <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">{data.inbound_address}</span>}
    </div>
  );
};
