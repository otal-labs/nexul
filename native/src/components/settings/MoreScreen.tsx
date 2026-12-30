import * as Application from "expo-application";
import { useRouter } from "expo-router";
import { View } from "react-native";

import { useDestinations, type Destination } from "@/components/bar/destinations";
import { Row } from "@/components/Row";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { CapsuleButton } from "@/components/ui/capsule";
import { Search, Settings } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { useSessionStore } from "@/stores/sessionStore";

const Places = ({ places }: { places: Destination[] }) => {
  const router = useRouter();
  return places.map((place) => (
    <Row key={place.href} inset chevron leading={<Icon as={place.icon} className="size-[21px] text-soft-foreground" />} title={place.label} onPress={() => router.push(place.href)} />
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
        <View className="gap-3.5 px-4 pt-2">
          <Well>
            <Places places={work} />
          </Well>
          {admin.length > 0 && (
            <Well title="Instance">
              <Places places={admin} />
            </Well>
          )}
          <View className="items-center gap-0.5 pt-3">
            {host && (
              <Text numberOfLines={1} className="text-row text-muted-foreground">
                {host}
              </Text>
            )}
            <Text className="text-row text-muted-foreground">{`v${Application.nativeApplicationVersion ?? "dev"}`}</Text>
          </View>
        </View>
      </ScreenScroll>
    </Screen>
  );
};
