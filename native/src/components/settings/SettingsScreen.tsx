import * as Application from "expo-application";
import { useRouter } from "expo-router";

import { Group } from "@/components/Group";
import { MissedMailSection } from "@/components/settings/MissedMailSection";
import { ProfileSection } from "@/components/settings/ProfileSection";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { ShippedDigestCard } from "@/components/settings/ShippedDigestCard";
import { SignInAccounts } from "@/components/settings/SignInAccounts";
import { SignOutButton } from "@/components/settings/SignOutButton";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Text } from "@/components/ui/text";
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
        <Group>
          <SettingsRow picks label="Workspace" meta={workspace?.name ?? ""} onPress={() => router.push("/more/settings/workspace")} />
          <SettingsRow label="Appearance" meta={appearanceLabel[appearance]} onPress={() => router.push("/more/settings/appearance")} />
          <SettingsRow label="Devices" onPress={() => router.push("/more/settings/devices")} />
        </Group>
        <ShippedDigestCard />
        <MissedMailSection />
        <SignInAccounts />
        <SignOutButton />
        <Text className="pt-6 text-center text-row text-muted-foreground">{`Nexul ${Application.nativeApplicationVersion ?? "dev"}`}</Text>
      </ScreenScroll>
    </Screen>
  );
};
