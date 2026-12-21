import * as Application from "expo-application";
import { useRouter } from "expo-router";
import Activity from "lucide-react-native/icons/activity";
import BellRing from "lucide-react-native/icons/bell-ring";
import CalendarDays from "lucide-react-native/icons/calendar-days";
import DatabaseBackup from "lucide-react-native/icons/database-backup";
import FileArchive from "lucide-react-native/icons/file-archive";
import Brain from "lucide-react-native/icons/brain";
import FileText from "lucide-react-native/icons/file-text";
import Import from "lucide-react-native/icons/import";
import Laptop from "lucide-react-native/icons/laptop";
import Search from "lucide-react-native/icons/search";
import Server from "lucide-react-native/icons/server";
import Settings from "lucide-react-native/icons/settings";
import UserCheck from "lucide-react-native/icons/user-check";
import ShieldCheck from "lucide-react-native/icons/shield-check";
import Workflow from "lucide-react-native/icons/workflow";
import Zap from "lucide-react-native/icons/zap";
import { ScrollView, View } from "react-native";

import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { SettingsRow } from "@/components/settings/SettingsRow";
import { FieldScreen } from "@/components/FieldScreen";
import { Text } from "@/components/ui/text";
import { useShowAccessReview } from "@/hooks/AccessReviewHooks";
import { useShowAuditRow } from "@/hooks/AuditChainHooks";
import { useShowInstanceRows } from "@/hooks/BackupHooks";
import { useShowExportsRow } from "@/hooks/ExportHooks";
import { useShowDestinationsRow } from "@/hooks/NotificationDestinationHooks";
import { useShowRunnersRow } from "@/hooks/RunnerHooks";
import { useAreaAccess, useFetchMyRole, useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { useSessionStore } from "@/stores/sessionStore";

// Docs, Plays and Runners land under this same tab as siblings build their own route folders; this screen only links by path.
export const MoreScreen = () => {
  const router = useRouter();
  const host = useSessionStore((s) => s.host);
  const workspace = useSelectedWorkspace();
  const showRunners = useShowRunnersRow();
  const showInstance = useShowInstanceRows();
  const showAudit = useShowAuditRow();
  const showAccessReview = useShowAccessReview();
  const showDestinations = useShowDestinationsRow();
  const showExports = useShowExportsRow();
  const showPlays = useAreaAccess()?.("plays") === true;
  const showAutomations = useAreaAccess()?.("automations") === true;
  const showMemories = useAreaAccess()?.("memories") === true;
  // The server lets only a workspace Owner import.
  const showImport = useFetchMyRole().data?.roles?.some((role) => role.is_owner) === true;

  return (
    <FieldScreen>
      <ScrollView className="flex-1" contentContainerClassName="pb-6">
        <ScreenHeader eyebrow={workspace?.name} title="More" />
        <View className="gap-6 px-4">
          <SettingsCard>
            <SettingsRow first icon={Search} label="Search" onPress={() => router.push("/more/search")} />
            <SettingsRow icon={CalendarDays} label="Calendar" onPress={() => router.push("/more/calendar")} />
            <SettingsRow icon={FileText} label="Docs" onPress={() => router.push("/more/docs")} />
            {showMemories && <SettingsRow icon={Brain} label="Memories" onPress={() => router.push("/more/memories")} />}
            {showPlays && <SettingsRow icon={Zap} label="Plays" onPress={() => router.push("/more/plays")} />}
            {showAutomations && <SettingsRow icon={Workflow} label="Automations" onPress={() => router.push("/more/automations")} />}
            <SettingsRow icon={Laptop} label="Computers" onPress={() => router.push("/more/computers")} />
            {showRunners && <SettingsRow icon={Server} label="Runners" onPress={() => router.push("/more/runners")} />}
            {showDestinations && <SettingsRow icon={BellRing} label="Notification destinations" onPress={() => router.push("/more/destinations")} />}
            {showExports && <SettingsRow icon={FileArchive} label="Exports" onPress={() => router.push("/more/exports")} />}
            {showInstance && <SettingsRow icon={DatabaseBackup} label="Backups" onPress={() => router.push("/more/backups")} />}
            {showInstance && <SettingsRow icon={Activity} label="Play traces" onPress={() => router.push("/more/play-traces")} />}
            {showAudit && <SettingsRow icon={ShieldCheck} label="Audit log" onPress={() => router.push("/more/audit")} />}
            {showImport && <SettingsRow icon={Import} label="Import" onPress={() => router.push("/more/import")} />}
            {showAccessReview && <SettingsRow icon={UserCheck} label="Access review" onPress={() => router.push("/more/access-review")} />}
          </SettingsCard>
          <SettingsCard>
            <SettingsRow first icon={Settings} label="Your settings" onPress={() => router.push("/more/settings")} />
          </SettingsCard>
          <View className="items-center gap-1 pt-2">
            {host && (
              <Text numberOfLines={1} className="font-mono text-xs text-muted-foreground">
                {host}
              </Text>
            )}
            <Text className="font-mono text-xs text-muted-foreground">v{Application.nativeApplicationVersion ?? "dev"}</Text>
          </View>
        </View>
      </ScrollView>
    </FieldScreen>
  );
};
