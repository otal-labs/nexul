import * as Application from "expo-application";
import { useRouter } from "expo-router";
import { View } from "react-native";

import { useDestinations, type Destination } from "@/components/bar/destinations";
import { Group } from "@/components/Group";
import { Row } from "@/components/Row";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { CapsuleButton } from "@/components/ui/capsule";
import { Search, Settings } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { useSessionStore } from "@/stores/sessionStore";

const Places = ({ places }: { places: Destination[] }) => {
  const router = useRouter();
  return places.map((place) => (
    <Row key={place.href} chevron leading={<Icon as={place.icon} className="size-[21px] text-soft-foreground" />} title={place.label} onPress={() => router.push(place.href)} />
  ));
};

// Everything the bar's menu leads to, with what an instance's keepers need as well.
export const MoreScreen = () => {
  const router = useRouter();
  const host = useSessionStore((s) => s.host);
  const workspace = useSelectedWorkspace();
  const { work, admin } = useDestinations();
  return (
    <Screen
      root
      title={workspace?.name ?? "Menu"}
      actions={
        <>
          <CapsuleButton icon={Search} label="Search" onPress={() => router.push("/more/search")} />
          <CapsuleButton icon={Settings} label="Your settings" onPress={() => router.push("/more/settings")} />
        </>
      }
    >
      <ScreenScroll>
        <Group first>
          <Places places={work} />
        </Group>
        {admin.length > 0 && (
          <Group title="Instance">
            <Places places={admin} />
          </Group>
        )}
        <View className="items-center gap-0.5 pt-4">
          {host && (
            <Text numberOfLines={1} className="text-row text-muted-foreground">
              {host}
            </Text>
          )}
          <Text className="text-row text-muted-foreground">{`v${Application.nativeApplicationVersion ?? "dev"}`}</Text>
        </View>
      </ScreenScroll>
    </Screen>
  );
};
