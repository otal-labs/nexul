import { mailLevelLabels } from "@nexul/client-core/mailPreference";
import { useRouter } from "expo-router";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Group } from "@/components/Group";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { Text } from "@/components/ui/text";
import { useFetchMailPreference } from "@/hooks/EmailHooks";

// The web's Missed-item emails card as two rows; both open the one sheet that changes them.
export const MissedMailSection = () => {
  const router = useRouter();
  const { data, error, isPending } = useFetchMailPreference();
  const edit = () => router.push("/more/settings/missed-mail");

  return (
    <>
      {isPending && <LoadingDisplay message="Loading your emails" />}
      {error && <ErrorDisplay error={error} />}
      {data && (
        <Group>
          <SettingsRow picks label="Missed-item emails" meta={mailLevelLabels[data.level]} onPress={edit} />
          <SettingsRow picks label="Send them to" meta={data.address || "Not set"} onPress={edit} />
          {!data.mail_on && <Text className="px-5 pb-2 pt-1 text-row text-warning">Mail is off on this instance: your choice is kept, but nothing is sent until it is turned on.</Text>}
        </Group>
      )}
    </>
  );
};
