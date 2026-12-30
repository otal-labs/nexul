import { useRouter } from "expo-router";
import { ScrollView, useWindowDimensions } from "react-native";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { NowRuns } from "@/components/now/NowRuns";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { Zap } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useFetchWorkspacePlays } from "@/hooks/PlayHooks";

const NothingRunning = () => {
  const router = useRouter();
  const openPlays = () => {
    router.back();
    router.navigate("/more/plays");
  };
  return (
    <EmptyState
      size="compact"
      icon={Zap}
      title="Nothing running"
      message="A play you start shows here until it is done."
      action={
        <Button variant="outline" size="sm" onPress={openPlays}>
          <Text>Open plays</Text>
        </Button>
      }
    />
  );
};

// What the viewer's agents are doing across the workspace, one tap from anywhere.
export const NowSheet = () => {
  const { height } = useWindowDimensions();
  const { data: plays, error, isPending } = useFetchWorkspacePlays();
  return (
    <SheetBody>
      <SheetTitle title="Now" />
      <ScrollView style={{ maxHeight: height * 0.66 }} contentContainerClassName="gap-3 px-5 pb-1" keyboardShouldPersistTaps="handled">
        {isPending && <Skeleton message="Loading what runs now" rows={3} mark={20} sub />}
        {error && <ErrorDisplay error={error} />}
        {plays && <NowRuns plays={plays} inSheet empty={<NothingRunning />} />}
      </ScrollView>
    </SheetBody>
  );
};
