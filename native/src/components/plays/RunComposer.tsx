import { useRouter } from "expo-router";
import { memo, useState } from "react";
import { Pressable, TextInput, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { textMax } from "@nexul/client-core/textLimits";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FLOAT } from "@/components/ui/capsule";
import { ArrowUp } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useContinueRun, useSteerRun } from "@/hooks/TrailHooks";
import { cn } from "@/lib/utils";
import { runRoute, type RunTab } from "@/models/Play";

const STEER_MAX = 4000;

interface ComposerProps {
  label: string;
  placeholder: string;
  maxLength?: number;
  busy: boolean;
  error: Error | null;
  // Said over the empty field once a message has gone.
  sent?: string | false;
  // Calls done once the server took the message; until then, and when it refuses, the words stay.
  onSend: (message: string, done: () => void) => void;
}

// The one field a run is written to in, floating over its transcript.
const Composer = ({ label, placeholder, maxLength = textMax, busy, error, sent, onSend }: ComposerProps) => {
  const [message, setMessage] = useState("");
  const [ink, muted] = useCSSVariable(["--color-brand-foreground", "--color-muted-foreground"]);
  const ready = message.trim() !== "" && !busy;
  return (
    <View className={cn("-mx-1.5 min-w-0 flex-1 rounded-2xl px-1.5 py-1.5", FLOAT)}>
      {error && <ErrorDisplay error={error} className="px-3" />}
      {!error && sent && message === "" && <Text className="px-3 pt-1 text-row text-muted-foreground">{sent}</Text>}
      <View className="flex-row items-end">
        <TextInput
          multiline
          maxLength={maxLength}
          value={message}
          onChangeText={setMessage}
          placeholder={placeholder}
          aria-label={label}
          placeholderTextColorClassName="accent-muted-foreground"
      cursorColorClassName="accent-brand"
      selectionColorClassName="accent-brand/40"
          className="max-h-36 min-h-11 min-w-0 flex-1 px-3 py-2.5 font-sans text-body text-foreground"
        />
        <Pressable
          role="button"
          aria-label="Send"
          aria-disabled={!ready}
          disabled={!ready}
          onPress={() => onSend(message.trim(), () => setMessage(""))}
          className="size-11 items-center justify-center active:opacity-80"
        >
          <View className={cn("size-9 items-center justify-center rounded-full", ready ? "bg-brand" : "bg-secondary")}>
            <ArrowUp size={20} color={String(ready ? ink : muted)} />
          </View>
        </Pressable>
      </View>
    </View>
  );
};

// Steers a running run between its steps. Both are fed ids alone, so the run's frames never touch what is being typed.
export const RunSteerComposer = memo(({ trailId }: { trailId: string }) => {
  const steer = useSteerRun();
  return (
    <Composer
      label="Steer this run"
      placeholder="Steer it before its next step"
      maxLength={STEER_MAX}
      busy={steer.isPending}
      error={steer.error}
      sent={steer.isSuccess && "Sent to the run."}
      onSend={(message, done) => steer.mutate({ trailId, message }, { onSuccess: done })}
    />
  );
});
RunSteerComposer.displayName = "RunSteerComposer";

// Sends one message as the ended run's next turn, without the play's instructions again (ADR 0128); a gone thread
// starts the play again as a new run, which then opens in this one's place.
export const RunContinueComposer = memo(({ trailId, tab }: { trailId: string; tab: RunTab }) => {
  const router = useRouter();
  const next = useContinueRun();
  return (
    <Composer
      label="What the agent should do next"
      placeholder="What should it do next?"
      busy={next.isPending}
      error={next.error}
      onSend={(message, done) =>
        next.mutate(
          { trailId, message },
          {
            onSuccess: (run) => {
              done();
              if (run.id !== trailId) router.replace(runRoute(tab, run.id));
            },
          },
        )
      }
    />
  );
});
RunContinueComposer.displayName = "RunContinueComposer";
