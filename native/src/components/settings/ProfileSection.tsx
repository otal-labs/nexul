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
    <View className="flex-row items-center gap-3.5 px-5 pb-4 pt-1.5">
      {isPending && <LoadingDisplay message="Loading your profile" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {user && (
        <>
          <PersonAvatar person={{ user_id: user.id, login: user.login, display_name: name, avatar_url: effectiveAvatar(user) }} size={48} />
          <View className="min-w-0 flex-1">
            <Text numberOfLines={1} className="text-body font-semibold">
              {name}
            </Text>
            <Text numberOfLines={1} className="text-label text-muted-foreground">
              {user.login}
            </Text>
          </View>
        </>
      )}
    </View>
  );
};
