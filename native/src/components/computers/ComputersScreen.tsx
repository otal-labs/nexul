import Laptop from "lucide-react-native/icons/laptop";
import { useState } from "react";
import { ScrollView, View } from "react-native";

import { AddComputerPanel } from "@/components/computers/AddComputerPanel";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FieldScreen } from "@/components/FieldScreen";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useEnrollComputer, useListComputers } from "@/hooks/ComputerHooks";
import { computerName, computerStateText, type ComputerEnrollment } from "@/models/Computer";

// The viewer's computers, live, and Add a computer, whose one-time command stays on this screen until Done.
export const ComputersScreen = () => {
  const { data, error, isPending } = useListComputers();
  const enroll = useEnrollComputer();
  // The last command made, kept while a new one is minted so a failed re-mint leaves it and its reason in place; never cached.
  const [enrollment, setEnrollment] = useState<ComputerEnrollment>();
  const mint = (computerId: string | undefined) => enroll.mutate(computerId, { onSuccess: setEnrollment });
  const added = enrollment && (data?.find((c) => c.id === enrollment.computer.id) ?? enrollment.computer);
  // A computer still waiting for its app is the open command's business, not the list's.
  const listed = data?.filter((c) => !c.unfinished && c.id !== added?.id);

  return (
    <FieldScreen>
      <ScrollView className="flex-1" contentContainerClassName="gap-4 px-4 pb-6">
        <ScreenHeader title="Computers" className="px-0" />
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
        {!enrollment && (
          <Button aria-busy={enroll.isPending} disabled={enroll.isPending} onPress={() => mint(undefined)}>
            <Text>{enroll.isPending ? "Making the command…" : "Add a computer"}</Text>
          </Button>
        )}
        {!enrollment && enroll.error && <ErrorDisplay error={enroll.error} className="px-0" />}
        {isPending && <LoadingDisplay message="Loading computers" />}
        {error && <ErrorDisplay error={error} className="px-0" />}
        {listed && listed.length === 0 && !enrollment && <EmptyState icon={Laptop} title="No computers yet" message="Add one to run agents on it." size="compact" />}
        {listed && listed.length > 0 && (
          <View className="overflow-hidden rounded-xl border border-border bg-card">
            {listed.map((c, i) => (
              <View key={c.id} accessible className={i === 0 ? "gap-0.5 px-4 py-3" : "gap-0.5 border-t border-border px-4 py-3"}>
                <Text className="text-row font-medium">{computerName(c)}</Text>
                <Text className="text-xs text-muted-foreground">{computerStateText(c)}</Text>
              </View>
            ))}
          </View>
        )}
      </ScrollView>
    </FieldScreen>
  );
};
