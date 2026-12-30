import { useLocalSearchParams } from "expo-router";
import { ScrollView, useWindowDimensions, View } from "react-native";

import type { EntityAnswer } from "@nexul/client-core/actionState";
import { OWN_TOKEN_LINE, PLAY_TOOLSET_LABELS } from "@nexul/client-core/plays";
import { tokenSplit, tokenTotal } from "@nexul/client-core/tokenUsage";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useCanActOnRun, useFetchTrail, useSetTeammatesSteer } from "@/hooks/TrailHooks";
import type { Trail } from "@/models/Trail";

// A starter opens their own run to teammates whatever their role holds.
const OWN_RUN: EntityAnswer = { allowed: true, source: { sentence: "" } };

// The starter's switch, and a plays:write holder's way to turn it off, while the run works.
const TeammatesSteer = ({ trail }: { trail: Trail }) => {
  const { data: me } = useFetchMe(true);
  const canAct = useCanActOnRun(trail);
  const set = useSetTeammatesSteer(trail.id);
  const starter = me?.user.id === trail.starter_id;
  const teammates = trail.teammates_steer ?? false;
  const shown = trail.state === "running" && (starter || (canAct && teammates));
  return (
    <>
      {shown && (
        <Well className="bg-popover-card">
          <Row
            inset
            title="Teammates can steer"
            trailing={
              <ActionSwitch
                permission="plays:write"
                projectId={trail.project_id}
                answer={starter ? OWN_RUN : undefined}
                verb="change who steers runs"
                label="Teammates can steer"
                value={teammates}
                disabled={set.isPending}
                onValueChange={(on) => set.mutate(on)}
              />
            }
          />
        </Well>
      )}
      {set.error && <ErrorDisplay error={set.error} className="px-2" />}
    </>
  );
};

const Fact = ({ label, value, sub }: { label: string; value: string; sub: string }) => (
  <FactRow label={label}>
    <View className="min-w-0 flex-1 items-end">
      <Text className="text-right text-label font-medium tabular-nums">{value}</Text>
      {sub !== "" && <Text className="text-right text-row tabular-nums text-muted-foreground">{sub}</Text>}
    </View>
  </FactRow>
);

// The Nexul tools the run was given, the tokens it used, how many secrets its saved steps hide, and the values it was started with.
const RunFacts = ({ trail }: { trail: Trail }) => {
  const toolset = trail.toolset ?? "full";
  const masked = trail.masked ?? 0;
  const inputs = Object.entries(trail.inputs ?? {});
  return (
    <>
      <Well className="bg-popover-card">
        <Fact label="Nexul tools" value={PLAY_TOOLSET_LABELS[toolset]} sub={toolset === "full" ? "" : OWN_TOKEN_LINE} />
        {trail.usage && <Fact label="Tokens" value={tokenTotal(trail.usage)} sub={tokenSplit(trail.usage)} />}
        {masked > 0 && <Fact label="Masked" value={masked === 1 ? "1 secret" : `${masked} secrets`} sub="Hidden before the steps were saved" />}
      </Well>
      {inputs.length > 0 && (
        <Well title="Inputs" className="bg-popover-card">
          {inputs.map(([name, value]) => (
            <FactRow key={name} label={name}>
              <Text selectable className="shrink text-label font-medium">
                {value}
              </Text>
            </FactRow>
          ))}
        </Well>
      )}
    </>
  );
};

// What a run was given and what it used, and who may steer it: read once, so it stays off the run itself.
export const RunDetailsSheet = () => {
  const { height } = useWindowDimensions();
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: trail, error, isPending } = useFetchTrail(id);
  return (
    <SheetBody>
      <SheetTitle title={trail?.play_label ?? "Run"} />
      <ScrollView style={{ maxHeight: height * 0.66 }} contentContainerClassName="gap-3 px-3 pb-1">
        {isPending && <Skeleton message="Loading the run" rows={3} />}
        {error && <ErrorDisplay error={error} notFound="This run doesn't exist, or you can't see it." />}
        {trail && <TeammatesSteer trail={trail} />}
        {trail && <RunFacts trail={trail} />}
      </ScrollView>
    </SheetBody>
  );
};
