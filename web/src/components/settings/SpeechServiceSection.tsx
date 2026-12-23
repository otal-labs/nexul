import { AudioLines, Trash2 } from "lucide-react";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { ModelServiceDialog } from "@/components/settings/ModelServiceDialog";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useRemoveSpeechService, useSaveSpeechService, useSpeechService, useTestSpeechService } from "@/hooks/CallNotesHooks";
import type { ModelService } from "@/models/ModelService";

const RemoveButton = () => {
  const remove = useRemoveSpeechService();
  return (
    <ConfirmDestroyButton
      icon={Trash2}
      idleLabel="Turn off"
      confirmLabel="Turn off call notes"
      labelled
      loading={remove.isPending}
      onConfirm={() => remove.mutate()}
      gate={{ permission: "instance:write", verb: "turn call notes off" }}
    />
  );
};

const Body = ({ service }: { service: ModelService }) => {
  const save = useSaveSpeechService();
  const test = useTestSpeechService();
  return (
    <>
      <InlineNotice tone="warning" title="Some countries need a clear yes from everyone">
        In a call with notes on, everyone is included unless they opt out, and what they say is sent to this address. Checking what the law asks of you is yours to do.
      </InlineNotice>
      <SettingsRows>
        <SettingsRow label="Address" description="Changing it stops the notes running in any call.">
          <div className="flex w-full flex-wrap items-center justify-end gap-x-3 gap-y-2">
            {service.url !== "" && (
              <span className="min-w-0 text-right">
                <span className="block font-mono text-xs break-all">{service.model}</span>
                <span className="block text-xs break-all text-muted-foreground">{service.url}</span>
              </span>
            )}
            <ModelServiceDialog
              id="speech_service"
              saved={service}
              title="Speech to text"
              modelPlaceholder="whisper-1"
              testWhy="A second of silence is sent, and text must come back."
              onTest={test}
              onSave={save.mutateAsync}
            >
              A speech model at an address that speaks the OpenAI format: your own Whisper server or a paid one. What people say in a call with notes on is sent there.
            </ModelServiceDialog>
          </div>
        </SettingsRow>
      </SettingsRows>
    </>
  );
};

// The Owner's card; switching the address stops the notes running anywhere, whose notice names the old one.
export const SpeechServiceSection = () => {
  const { data, isPending, error } = useSpeechService();
  const on = !!data && data.url !== "";
  return (
    <SettingsCard
      id="speech-service"
      title="Speech to text"
      description="Where call notes send speech to become text. Off until you set an address."
      icon={AudioLines}
      aside={data && <SettingsStatus tone={on ? "success" : "muted"}>{on ? "On" : "Off"}</SettingsStatus>}
      footer={on ? <RemoveButton /> : undefined}
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && <Body service={data} />}
    </SettingsCard>
  );
};
