import { View } from "react-native";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Group } from "@/components/Group";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Text } from "@/components/ui/text";
import { useFetchShippedDigest, useSetShippedDigest } from "@/hooks/ShippedHooks";

// Off until the person turns it on; the server files the notice from what they can open, no run writes it.
export const ShippedDigestCard = () => {
  const { data, error, isPending } = useFetchShippedDigest();
  const set = useSetShippedDigest();
  return (
    <Group>
      {isPending && <LoadingDisplay message="Loading the weekly digest" />}
      {error && <ErrorDisplay error={error} />}
      {data && (
        <View className="gap-0.5 px-5 py-2">
          <View className="flex-row items-center gap-3">
            <Text className="min-w-0 flex-1 text-body font-medium">Weekly digest</Text>
            {/* One's own setting, which every role may change. */}
            <ActionSwitch permission={[]} label="Weekly digest" value={data.on} disabled={set.isPending} onValueChange={(on) => set.mutate(on)} />
          </View>
          <Text className="pr-14 text-row text-muted-foreground">
            Each Monday, what each project shipped last week, in your Inbox.
          </Text>
          {set.error && <ErrorDisplay error={set.error} className="px-0" />}
        </View>
      )}
    </Group>
  );
};
