import { useRouter } from "expo-router";
import { View } from "react-native";

import { MissedMailSection } from "@/components/settings/MissedMailSection";
import { ProfileSection } from "@/components/settings/ProfileSection";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { ShippedDigestCard } from "@/components/settings/ShippedDigestCard";
import { SignInAccounts } from "@/components/settings/SignInAccounts";
import { SignOutButton } from "@/components/settings/SignOutButton";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { BuildingComplex, MonitorSmartphone, SunMoon } from "@/components/ui/glyphs";
import { Well } from "@/components/Well";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { appearanceLabel, useAppearanceStore } from "@/stores/appearanceStore";

export const SettingsScreen = () => {
  const router = useRouter();
  const appearance = useAppearanceStore((s) => s.appearance);
  const workspace = useSelectedWorkspace();

  return (
    <Screen title="Your settings">
      <ScreenScroll>
        <RecordTitle title="Your settings" />
        <ProfileSection />
        <View className="gap-3.5 px-4 pt-5">
          <Well>
            <SettingsRow icon={SunMoon} label="Appearance" meta={appearanceLabel[appearance]} onPress={() => router.push("/more/settings/appearance")} />
            <SettingsRow icon={MonitorSmartphone} label="Devices" onPress={() => router.push("/more/settings/devices")} />
            <SettingsRow icon={BuildingComplex} label="Workspace" meta={workspace?.name ?? ""} onPress={() => router.push("/more/settings/workspace")} />
          </Well>
          <ShippedDigestCard />
          <MissedMailSection />
          <SignInAccounts />
          <SignOutButton />
        </View>
      </ScreenScroll>
    </Screen>
  );
};
