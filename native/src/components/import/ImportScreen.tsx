import { importFromFile, importOpen, importOutcome, importSourceLabel, ImportState } from "@nexul/client-core/imports";
import { Stack } from "expo-router";
import { ScrollView, View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ImportFailures, ImportStateLine } from "@/components/import/ImportParts";
import { ImportRunCard } from "@/components/import/ImportRunCard";
import { StartImportForm } from "@/components/import/StartImportForm";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RelativeTime } from "@/components/RelativeTime";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Text } from "@/components/ui/text";
import { useFetchImports } from "@/hooks/ImportHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";

// The imports that have ended, newest first; their credentials are already gone.
const History = ({ imports }: { imports: NonNullable<ReturnType<typeof useFetchImports>["data"]> }) => {
  const { data: projects } = useFetchProjects();
  return (
    <SettingsCard title="Past imports">
      {imports.length === 0 && <Text className="px-4 py-3.5 text-row text-muted-foreground">None yet. An import is listed here once it ends.</Text>}
      {imports.map((imp, i) => {
        const project = projects?.find((p) => p.id === imp.project_id)?.name;
        return (
          <View key={imp.id} className={i > 0 ? "border-t border-border" : ""}>
            <View className="gap-1 px-4 py-3">
              <View className="flex-row items-baseline gap-3">
                <Text numberOfLines={2} className="min-w-0 flex-1 text-row">
                  {`${importSourceLabel(imp.source)}${imp.from && !importFromFile(imp.source) ? ` ${imp.from}` : ""}${project ? ` into ${project}` : ""}`}
                </Text>
                <Text className="text-xs text-muted-foreground"><RelativeTime iso={imp.updated_at} /></Text>
              </View>
              <View className="flex-row items-center gap-2">
                <ImportStateLine state={imp.state} />
              </View>
              <Text className="text-xs text-muted-foreground">{importOutcome(imp)}</Text>
            </View>
            {imp.state !== ImportState.Cancelled && imp.report.failures.length > 0 && <ImportFailures imp={imp} />}
          </View>
        );
      })}
    </SettingsCard>
  );
};

// The workspace's one open import, or the form to start one, over the imports that have ended. Only its Owner gets here.
export const ImportScreen = () => {
  const workspace = useSelectedWorkspace();
  const { data: imports, error, isPending } = useFetchImports();
  const open = imports?.find(importOpen);
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8" keyboardShouldPersistTaps="handled">
      <Stack.Screen options={{ title: "Import" }} />
      <ScreenHeader eyebrow={workspace?.name} title="Import" meta="Tickets and docs from another tool" className="pt-2" />
      <View className="gap-6 px-4">
        {isPending && <LoadingDisplay message="Loading imports" />}
        {error && <ErrorDisplay error={error} className="px-0" />}
        {open && <ImportRunCard imp={open} />}
        {imports && !open && <StartImportForm />}
        {imports && <History imports={imports.filter((imp) => !importOpen(imp))} />}
      </View>
    </ScrollView>
  );
};
