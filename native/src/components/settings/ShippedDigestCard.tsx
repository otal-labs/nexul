import { View } from "react-native";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/SettingsCard";
import { Text } from "@/components/ui/text";
import { useFetchShippedDigest, useSetShippedDigest } from "@/hooks/ShippedHooks";

// Off until the person turns it on; the server files the notice from what they can open, no run writes it.
export const ShippedDigestCard = () => {
  const { data, error, isPending } = useFetchShippedDigest();
  const set = useSetShippedDigest();
  return (
    <SettingsCard title="Notifications">
      {isPending && <LoadingDisplay message="Loading the weekly digest" />}
      {error && <ErrorDisplay error={error} />}
      {data && (
        <View className="gap-2 px-4 py-3">
          <View className="flex-row items-center gap-3">
            <Text className="min-w-0 flex-1 text-body">Weekly digest</Text>
            {/* One's own setting, which every role may change. */}
            <ActionSwitch permission={[]} label="Weekly digest" value={data.on} disabled={set.isPending} onValueChange={(on) => set.mutate(on)} />
          </View>
          <Text className="text-row text-muted-foreground">
            Each Monday, one inbox item per project listing last week&apos;s finished tickets and deploys, only what you can open.
          </Text>
          {set.error && <ErrorDisplay error={set.error} className="px-0" />}
        </View>
      )}
    </SettingsCard>
  );
};
