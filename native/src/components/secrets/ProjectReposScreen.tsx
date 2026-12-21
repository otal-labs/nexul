import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import { Pressable, ScrollView, View } from "react-native";

import { secretScanOf, type SecretScan } from "@nexul/client-core/secretFindings";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useNotification } from "@/hooks/NotificationHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchProjectRepos, useFetchSecretScans } from "@/hooks/SecretScanHooks";
import { cn } from "@/lib/utils";
import type { RepoRef } from "@/models/Project";

// What the row says of its scan, open findings first even once it is off; a count shows only to who may see findings, since the server sends it only to them.
const scanLine = (scan: SecretScan | undefined): { label: string; dot: string } => {
  if (scan?.open) return { label: `${scan.open} open`, dot: "bg-destructive" };
  if (!scan?.enabled) return { label: "Scan off", dot: "bg-muted-foreground" };
  if (scan.open === undefined) return { label: "Scan on", dot: "bg-success" };
  return { label: "None open", dot: "bg-success" };
};

interface RepoRowProps {
  repo: RepoRef;
  line: { label: string; dot: string } | undefined;
  first: boolean;
  onOpen: (() => void) | undefined;
}

const RepoRow = ({ repo, line, first, onOpen }: RepoRowProps) => (
  <Pressable
    role={onOpen ? "button" : undefined}
    accessibilityLabel={line ? `${repo.full_name}, ${line.label}` : repo.full_name}
    disabled={!onOpen}
    onPress={onOpen}
    className={cn("min-h-14 flex-row items-center gap-3 px-4 py-3", onOpen && "active:bg-accent", !first && "border-t border-border")}
  >
    <Text numberOfLines={2} className="min-w-0 flex-1 font-mono text-row">
      {repo.full_name}
    </Text>
    {line && <View className={cn("size-2 rounded-full", line.dot)} />}
    {line && <Text className="text-row text-muted-foreground">{line.label}</Text>}
    {onOpen && <Icon as={ChevronRight} size={16} className="text-muted-foreground" />}
  </Pressable>
);

// A project's repositories and how each one's secret scan stands; a repository whose findings the viewer may see opens them.
export const ProjectReposScreen = () => {
  const router = useRouter();
  // A secrets notice opens here with its title, which names the repository; a link names only the id, so the text is the server's.
  const { projectId, notice: noticeId } = useLocalSearchParams<{ projectId: string; notice?: string }>();
  const notice = useNotification(noticeId).data?.subject_title;
  const { data: project } = useFetchProject(projectId);
  const repos = useFetchProjectRepos(projectId);
  const { data: scans } = useFetchSecretScans(projectId);
  const open = (scan: SecretScan | undefined) =>
    scan?.open !== undefined ? () => router.push({ pathname: "/board/findings/[projectId]", params: { projectId, owner: scan.owner, repo: scan.repo } }) : undefined;

  return (
    <ProjectRevokedGate projectId={projectId}>
      <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
        <Stack.Screen options={{ title: "Repositories" }} />
        <ScreenHeader eyebrow={project?.name} title="Repositories" meta="Secrets each push adds to the default branch" className="pt-2" />
        <View className="gap-6 px-4">
          {notice && <Text className="rounded-xl border border-border bg-card px-4 py-3 text-body font-medium">{notice}</Text>}
          {repos.isPending && <LoadingDisplay message="Loading repositories" />}
          {repos.error && <ErrorDisplay error={repos.error} notFound="This project doesn't exist or you can't open it." className="px-0" />}
          {repos.data && repos.data.length === 0 && <EmptyRow message="No repository is attached. Attach one on the web, in the project's settings." />}
          {repos.data && repos.data.length > 0 && (
            <View className="overflow-hidden rounded-xl border border-border bg-card">
              {repos.data.map((repo, i) => {
                const scan = secretScanOf(scans, repo.owner, repo.name);
                // No scans means the viewer may not read them (or they are loading), which is not "Scan off".
                return <RepoRow key={repo.full_name} repo={repo} line={scans && scanLine(scan)} first={i === 0} onOpen={open(scan)} />;
              })}
            </View>
          )}
          {repos.data && <Text className="px-1 text-row text-muted-foreground">Turning a scan on or off stays on the web, for an Owner.</Text>}
        </View>
      </ScrollView>
    </ProjectRevokedGate>
  );
};
