import { useState } from "react";
import { View } from "react-native";

import type { EntityAnswer } from "@nexul/client-core/actionState";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useCanActOnRun, useSetTeammatesSteer, useSteerRun } from "@/hooks/TrailHooks";
import type { Trail } from "@/models/Trail";

// A starter opens their own run to teammates whatever their role holds.
const OWN_RUN: EntityAnswer = { allowed: true, source: { sentence: "" } };

// Steers a running run between its steps: its starter always, a teammate once the starter lets teammates steer it.
// The starter's switch, and a plays:write holder's way to turn it off, sit under Send.
export const RunSteerForm = ({ trail }: { trail: Trail }) => {
  const { data: me } = useFetchMe(true);
  const canAct = useCanActOnRun(trail);
  const [message, setMessage] = useState("");
  const steer = useSteerRun();
  const setTeammates = useSetTeammatesSteer();
  const starter = me?.user.id === trail.starter_id;
  const teammates = trail.teammates_steer ?? false;
  if (!starter && !teammates) return null;

  const send = () => steer.mutate({ trailId: trail.id, message: message.trim() }, { onSuccess: () => setMessage("") });

  return (
    <View className="gap-2">
      <Microheader>Steer this run</Microheader>
      <Textarea
        aria-label="Steer this run"
        placeholder="The agent reads it before its next step."
        value={message}
        onChangeText={setMessage}
        numberOfLines={3}
        maxLength={4000}
        className="text-body"
      />
      {steer.error && <ErrorDisplay error={steer.error} className="px-0" />}
      {steer.isSuccess && message === "" && <Text className="text-row text-muted-foreground">Sent to the run.</Text>}
      <Button disabled={message.trim() === "" || steer.isPending} onPress={send} className="self-end px-5">
        <Text>{steer.isPending ? "Sending…" : "Send"}</Text>
      </Button>
      {(starter || (canAct && teammates)) && (
        <View className="min-h-12 flex-row items-center justify-between gap-3">
          <Text className="shrink text-row">Teammates can steer</Text>
          <ActionSwitch
            permission="plays:write"
            projectId={trail.project_id}
            answer={starter ? OWN_RUN : undefined}
            verb="change who steers runs"
            label="Teammates can steer"
            value={teammates}
            disabled={setTeammates.isPending}
            onValueChange={(on) => setTeammates.mutate({ trailId: trail.id, on })}
          />
        </View>
      )}
      {setTeammates.error && <ErrorDisplay error={setTeammates.error} className="px-0" />}
    </View>
  );
};
