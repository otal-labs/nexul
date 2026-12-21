import { mailLevelLabels } from "@nexul/client-core/mailPreference";
import { useRouter } from "expo-router";
import AtSign from "lucide-react-native/icons/at-sign";
import MailClock from "lucide-react-native/icons/mail-clock";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/SettingsCard";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { Text } from "@/components/ui/text";
import { useFetchMailPreference } from "@/hooks/EmailHooks";

// The web's Missed-item emails card as two rows; both open the one sheet that changes them.
export const MissedMailSection = () => {
  const router = useRouter();
  const { data, error, isPending } = useFetchMailPreference();
  const edit = () => router.push("/more/settings/missed-mail");

  return (
    <View className="gap-2">
      {isPending && <LoadingDisplay message="Loading your emails" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {data && (
        <SettingsCard title="Missed-item emails">
          <SettingsRow first icon={MailClock} label="Send" meta={mailLevelLabels[data.level]} onPress={edit} />
          <SettingsRow icon={AtSign} label="Address" meta={data.address || "Not set"} onPress={edit} />
        </SettingsCard>
      )}
      {data && !data.mail_on && (
        <Text className="px-1 text-xs text-warning">Mail is off on this instance: your choice is kept, but nothing is sent until it is turned on.</Text>
      )}
    </View>
  );
};
