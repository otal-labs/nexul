import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import Package from "lucide-react-native/icons/package";
import { Pressable, ScrollView, View } from "react-native";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { ReleaseStateMark } from "@/components/release/ReleaseStateMark";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Text } from "@/components/ui/text";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchReleases } from "@/hooks/ReleaseHooks";
import { cn } from "@/lib/utils";
import type { Release } from "@/models/Release";

const countLine = (total: number) => `${total} ${total === 1 ? "release" : "releases"}`;

// A project's releases, newest first as the server orders them; adding and changing one stays on the web.
export const ReleasesScreen = () => {
  const router = useRouter();
  const { projectId } = useLocalSearchParams<{ projectId: string }>();
  const { data: project } = useFetchProject(projectId);
  const { data, error, isPending } = useFetchReleases(projectId);

  return (
    <ProjectRevokedGate projectId={projectId}>
      <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
        <Stack.Screen options={{ title: "Releases" }} />
        <ScreenHeader eyebrow={project?.name} title="Releases" meta={data && countLine(data.total)} className="pt-2" />
        {isPending && <LoadingDisplay message="Loading releases" />}
        {error && <ErrorDisplay error={error} notFound="This project doesn't exist or you can't open it." />}
        {data && data.items.length === 0 && <EmptyState icon={Package} title="No releases yet" message="Releases added on the web show here." />}
        {data && data.items.length > 0 && (
          <View className="mx-4 overflow-hidden rounded-xl border border-border bg-card">
            {data.items.map((release, i) => (
              <ReleaseRow key={release.id} release={release} first={i === 0} onPress={() => router.push(`/board/release/${release.id}`)} />
            ))}
          </View>
        )}
      </ScrollView>
    </ProjectRevokedGate>
  );
};

const ReleaseRow = ({ release, first, onPress }: { release: Release; first: boolean; onPress: () => void }) => (
  <Pressable role="button" onPress={onPress} className={cn("min-h-14 gap-1 px-4 py-3 active:bg-accent", !first && "border-t border-border")}>
    <View className="flex-row items-center gap-3">
      <Text numberOfLines={2} className="min-w-0 flex-1 text-body font-medium">
        {release.name}
      </Text>
      {release.date !== "" && <Text className="font-mono text-xs text-muted-foreground">{release.date}</Text>}
    </View>
    <ReleaseStateMark state={release.state} />
  </Pressable>
);
