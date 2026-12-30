import { useState } from "react";
import { View } from "react-native";

import { AddComputerPanel } from "@/components/computers/AddComputerPanel";
import { Dot } from "@/components/Dot";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { Laptop, Plus } from "@/components/ui/glyphs";
import { useEnrollComputer, useListComputers } from "@/hooks/ComputerHooks";
import { computerName, computerReady, computerStateText, type Computer, type ComputerEnrollment } from "@/models/Computer";
import { useClockStore } from "@/stores/clockStore";

const stateDot = (computer: Computer) => {
  if (computerReady(computer)) return "bg-success";
  return computer.runner?.connected ? "bg-warning-mark" : "bg-faint";
};

// The viewer's computers, live, and Add a computer, whose one-time command stays on this screen until Done.
export const ComputersScreen = () => {
  const { data, error, isPending } = useListComputers();
  const enroll = useEnrollComputer();
  const now = useClockStore((s) => s.now);
  // The last command made, kept while a new one is minted so a failed re-mint leaves it and its reason in place; never cached.
  const [enrollment, setEnrollment] = useState<ComputerEnrollment>();
  const mint = (computerId: string | undefined) => enroll.mutate(computerId, { onSuccess: setEnrollment });
  const added = enrollment && (data?.find((c) => c.id === enrollment.computer.id) ?? enrollment.computer);
  // A computer still waiting for its app is the open command's business, not the list's.
  const listed = data?.filter((c) => !c.unfinished && c.id !== added?.id);

  return (
    <Screen
      place
      title="Computers"
      actions={!enrollment && <CapsuleButton icon={Plus} label={enroll.isPending ? "Making the command" : "Add a computer"} disabled={enroll.isPending} onPress={() => mint(undefined)} />}
    >
      <ScreenScroll>
        {!enrollment && enroll.error && <ErrorDisplay error={enroll.error} />}
        {isPending && <Skeleton message="Loading computers" rows={3} mark={9} sub />}
        {error && <ErrorDisplay error={error} />}
        <View className="gap-3.5 px-4">
          {enrollment && added && (
            <AddComputerPanel
              enrollment={enrollment}
              computer={added}
              renewing={enroll.isPending}
              renewError={enroll.error}
              onRenew={() => mint(added.id)}
              onDone={() => {
                setEnrollment(undefined);
                enroll.reset();
              }}
            />
          )}
          {listed && listed.length === 0 && !enrollment && <EmptyState icon={Laptop} title="No computers yet" message="Add one to run agents on it." size="compact" />}
        </View>
        {listed?.map((c) => (
          <View key={c.id} accessible>
            <Row leading={<Dot className={stateDot(c)} />} title={computerName(c)} sub={computerStateText(c, now)} />
          </View>
        ))}
      </ScreenScroll>
    </Screen>
  );
};
