import { useLocalSearchParams, useRouter } from "expo-router";
import { View } from "react-native";

import { secretScanOf, type SecretScan } from "@nexul/client-core/secretFindings";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { GitBranch } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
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
  onOpen: (() => void) | undefined;
}

const RepoRow = ({ repo, line, onOpen }: RepoRowProps) => (
  <Row
    inset
    aria-label={line ? `${repo.full_name}, ${line.label}` : repo.full_name}
    leading={<Icon as={GitBranch} className="size-[21px] text-soft-foreground" />}
    title={repo.full_name}
    trailing={
      line && (
        <View className="flex-row items-center gap-2">
          <View className={cn("size-2 rounded-full", line.dot)} />
          <Text className="text-row tabular-nums text-muted-foreground">{line.label}</Text>
        </View>
      )
    }
    chevron={!!onOpen}
    onPress={onOpen}
  />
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
      <Screen title="Repositories">
        <ScreenScroll>
          <RecordTitle eyebrow={project?.name} title="Repositories" meta="Secrets each push adds to the default branch" />
          {repos.isPending && <Skeleton message="Loading repositories" rows={4} />}
          {repos.error && <ErrorDisplay error={repos.error} notFound="This project doesn't exist or you can't open it." />}
          <View className="gap-3.5 px-4">
            {notice && <Text className="rounded-xl bg-destructive/15 px-4 py-3 text-body font-medium">{notice}</Text>}
            {repos.data && repos.data.length === 0 && <EmptyRow message="No repository is attached. Attach one on the web, in the project's settings." />}
            {repos.data && repos.data.length > 0 && (
              <Well>
                {repos.data.map((repo) => {
                  const scan = secretScanOf(scans, repo.owner, repo.name);
                  // No scans means the viewer may not read them (or they are loading), which is not "Scan off".
                  return <RepoRow key={repo.full_name} repo={repo} line={scans && scanLine(scan)} onOpen={open(scan)} />;
                })}
              </Well>
            )}
            {repos.data && <Text className="px-4 text-row text-muted-foreground">Turning a scan on or off stays on the web, for an Owner.</Text>}
          </View>
        </ScreenScroll>
      </Screen>
    </ProjectRevokedGate>
  );
};
