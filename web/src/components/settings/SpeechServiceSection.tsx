import { zodResolver } from "@hookform/resolvers/zod";
import { AudioLines, Trash2 } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";

import { errorMessage } from "@/api/client";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FormInput } from "@/components/FormInput";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { GatedSaveBar } from "@/components/settings/GatedSaveBar";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useRemoveSpeechService, useSaveSpeechService, useSpeechService, useTestSpeechService } from "@/hooks/CallNotesHooks";
import { useFlash } from "@/hooks/useFlash";
import { SpeechServiceFormSchema, speechServiceInput, type SpeechService, type SpeechServiceFormData } from "@/models/CallNotes";

const FORM_ID = "speech-service-form";
const CARD = { id: "speech-service", title: "Speech to text", icon: AudioLines };

const RemoveButton = () => {
  const remove = useRemoveSpeechService();
  return <ConfirmDestroyButton icon={Trash2} idleLabel="Remove" confirmLabel="Remove" labelled loading={remove.isPending} onConfirm={() => remove.mutate()} />;
};

const Body = ({ service }: { service: SpeechService }) => {
  const save = useSaveSpeechService();
  const test = useTestSpeechService();
  const [saved, flash] = useFlash();
  const form = useForm<SpeechServiceFormData>({
    values: { url: service.url, model: service.model },
    resetOptions: { keepDirtyValues: true },
    resolver: zodResolver(SpeechServiceFormSchema),
  });
  // Outside the form, whose kept edits would hold the typed key after the save took it.
  const [key, setKey] = useState("");
  const onSubmit = form.handleSubmit(async (data) => {
    try {
      const { url, model } = await save.mutateAsync(speechServiceInput(data, key));
      form.reset({ url, model });
      setKey("");
      flash();
    } catch (error) {
      toast.error(errorMessage(error));
    }
  });
  return (
    <SettingsCard
      {...CARD}
      description="Where call notes send speech to become text. Off until you set an address."
      aside={<SettingsStatus tone={service.set ? "success" : "muted"}>{service.set ? "On" : "Off"}</SettingsStatus>}
      footer={
        <>
          {service.set && <RemoveButton />}
          <Button type="button" variant="outline" size="sm" loading={test.isPending} onClick={form.handleSubmit((data) => test.mutate(speechServiceInput(data, key)))}>
            Test
          </Button>
          <GatedSaveBar
            permission="instance:write"
            verb="set the speech service"
            form={FORM_ID}
            dirty={form.formState.isDirty || key !== ""}
            saving={form.formState.isSubmitting}
            saved={saved}
            onDiscard={() => {
              form.reset();
              setKey("");
            }}
          />
        </>
      }
    >
      <InlineNotice tone="warning" title="Some countries need a clear yes from everyone">
        In a call with notes on, everyone is included unless they opt out, and what they say is sent to this address. Checking what the law asks of you is yours to do.
      </InlineNotice>
      <form id={FORM_ID} onSubmit={onSubmit}>
        <SettingsRows>
          <SettingsRow label="Address" htmlFor="speech-url" description="Your own Whisper server or a paid service that takes OpenAI's transcription format.">
            <div className="w-full">
              <FormInput control={form.control} name="url" id="speech-url" label="Address" hideLabel placeholder="https://speech.example.com/v1" autoComplete="off" />
            </div>
          </SettingsRow>
          <SettingsRow label="Model" htmlFor="speech-model" description="Empty for whisper-1.">
            <div className="w-full">
              <FormInput control={form.control} name="model" id="speech-model" label="Model" hideLabel placeholder="whisper-1" autoComplete="off" />
            </div>
          </SettingsRow>
          <SettingsRow label="Key" htmlFor="speech-key" description={service.has_key ? "Saved. Type a new one to replace it." : "Leave empty if the address needs none."}>
            <div className="w-full">
              <Input id="speech-key" type="password" autoComplete="new-password" maxLength={2000} placeholder={service.has_key ? "••••••••" : ""} value={key} onChange={(e) => setKey(e.target.value)} />
            </div>
          </SettingsRow>
        </SettingsRows>
      </form>
    </SettingsCard>
  );
};

// The Owner's card; switching the address stops the notes running anywhere, whose notice names the old one.
export const SpeechServiceSection = () => {
  const { data, isPending, error } = useSpeechService();
  if (data) return <Body service={data} />;
  return (
    <SettingsCard {...CARD}>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
    </SettingsCard>
  );
};
