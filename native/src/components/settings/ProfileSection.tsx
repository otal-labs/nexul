import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PersonAvatar } from "@/components/PersonAvatar";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { effectiveAvatar } from "@/models/User";

// Who this phone is signed in as. Read-only: a name and a picture are changed on the web.
export const ProfileSection = () => {
  const { data, error, isPending } = useFetchMe(true);
  const user = data?.user;
  const name = user ? user.display_name || user.name || user.login : "";

  return (
    <View className="items-center px-5 pt-2">
      {isPending && <LoadingDisplay message="Loading your profile" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {user && (
        <>
          <PersonAvatar person={{ user_id: user.id, login: user.login, display_name: name, avatar_url: effectiveAvatar(user) }} size={84} />
          <Text role="heading" numberOfLines={1} className="mt-3 font-display text-record-title-sm tracking-[-0.4px]">
            {name}
          </Text>
          <Text numberOfLines={1} className="text-label text-muted-foreground">
            {user.login}
          </Text>
        </>
      )}
    </View>
  );
};
