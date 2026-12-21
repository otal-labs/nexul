import { Stack } from "expo-router";
import { ScrollView, View } from "react-native";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ExportRow } from "@/components/exports/ExportRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SettingsCard } from "@/components/SettingsCard";
import { Text } from "@/components/ui/text";
import { useFetchExports } from "@/hooks/ExportHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { useSessionStore } from "@/stores/sessionStore";

// The workspace's latest exports and how each stands; starting one and saving its zip stay on the web.
export const ExportsScreen = () => {
  const workspace = useSelectedWorkspace();
  const host = useSessionStore((s) => s.host);
  const { data, error, isPending } = useFetchExports();
  const { data: projects } = useFetchProjects();
  const webPage = host && workspace ? `${host}/${workspace.slug}/configuration/export` : null;
  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Exports" }} />
      <ScreenHeader eyebrow={workspace?.name} title="Exports" meta="A project's tickets, docs and files as one zip" className="pt-2" />
      <View className="gap-6 px-4">
        {isPending && <LoadingDisplay message="Loading exports" />}
        {error && <ErrorDisplay error={error} notFound="You can't export this workspace's projects." className="px-0" />}
        {data && data.length === 0 && <EmptyRow message="No exports yet. Start one on the web, under Configuration, Export." />}
        {data && data.length > 0 && (
          <SettingsCard>
            {data.map((e, i) => (
              <ExportRow key={e.id} item={e} project={projects?.find((p) => p.id === e.project_id)?.name ?? "A project"} webPage={webPage} first={i === 0} />
            ))}
          </SettingsCard>
        )}
        {data && <Text className="px-1 text-row text-muted-foreground">Starting an export and downloading its zip happen on the web.</Text>}
      </View>
    </ScrollView>
  );
};
