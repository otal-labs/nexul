import { useRouter } from "expo-router";
import { Pressable } from "react-native";

import { Group } from "@/components/Group";
import { LogOut } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

// Quiet, with only its word in red: the solid red belongs to the confirm sheet, where signing out is the one thing left to do.
export const SignOutButton = () => {
  const router = useRouter();

  return (
    <Group>
      <Pressable
        role="button"
        onPress={() => router.push({ pathname: "/more/settings/sign-out", params: { mode: "current" } })}
        className="min-h-12 flex-row items-center justify-between px-5 active:bg-accent"
      >
        <Text className="text-body font-medium text-destructive">Sign out</Text>
        <Icon as={LogOut} className="size-5 text-destructive" />
      </Pressable>
    </Group>
  );
};
