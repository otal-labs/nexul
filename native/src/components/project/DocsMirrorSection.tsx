import { View } from "react-native";

import type { DocsMirror } from "@nexul/client-core/docsMirror";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchDocsMirror, usePushDocsMirror } from "@/hooks/DocsMirrorHooks";
import { cn } from "@/lib/utils";
import { formatSendTime } from "@/lib/time";

// Read-only but for Push now: setting the mirror up is an Owner's act in the web app, as on the status page.
export const DocsMirrorSection = ({ projectId }: { projectId: string }) => {
  const { data: mirror, error, isPending } = useFetchDocsMirror(projectId);
  const push = usePushDocsMirror(projectId);
  return (
    <View className="gap-2">
      <Well title="Docs in git">
        {isPending && <Skeleton message="Loading the docs mirror" rows={3} className="px-4" />}
        {error && !mirror && <ErrorDisplay error={error} className="px-4 pb-3" />}
        {mirror === null && <Text className="px-4 pb-3 text-label text-muted-foreground">Not set up.</Text>}
        {mirror && <MirrorFacts mirror={mirror} />}
        {mirror?.error && mirror.enabled && <Text className="px-4 pb-3 text-row text-destructive">Last push failed: {mirror.error}</Text>}
      </Well>
      {push.error && <ErrorDisplay error={push.error} className="px-4" />}
      {mirror?.enabled && (
        <ActionButton
          permission="docs:publish"
          projectId={projectId}
          verb="push docs"
          name="Push now"
          variant="outline"
          size="sm"
          hitSlop={4}
          className="ml-4 self-start"
          aria-busy={push.isPending}
          onPress={() => push.mutate()}
        >
          <Text>{push.isPending ? "Pushing…" : "Push now"}</Text>
        </ActionButton>
      )}
      {push.isSuccess && !mirror?.error && <Text className="px-4 text-row text-muted-foreground">Pushing docs now.</Text>}
      <Text className="px-4 text-row text-muted-foreground">Set it up in the web app, under Project settings, in Repositories.</Text>
    </View>
  );
};

const lastPush = (m: DocsMirror) => {
  if (!m.pushed_at) return "Not yet";
  return `${m.pushed_docs} ${m.pushed_docs === 1 ? "doc" : "docs"} · ${formatSendTime(m.pushed_at)}`;
};

const MirrorFacts = ({ mirror }: { mirror: DocsMirror }) => (
  <>
    <FactRow label="Mirror">
      <View className={cn("size-2 rounded-full", !mirror.enabled ? "bg-muted-foreground" : mirror.error ? "bg-destructive" : "bg-success")} />
      <Text className="text-label">{mirror.enabled ? "On" : "Off"}</Text>
    </FactRow>
    <FactRow label="Repository">
      <Text className="shrink text-right font-mono text-row">{mirror.repository}</Text>
    </FactRow>
    <FactRow label="Folder">
      <Text className="shrink text-right font-mono text-row">{mirror.path}</Text>
    </FactRow>
    <FactRow label="Branch">
      <Text className="shrink text-right font-mono text-row">{mirror.branch}</Text>
    </FactRow>
    <FactRow label="Last push">
      <Text className="shrink text-right text-label">{lastPush(mirror)}</Text>
    </FactRow>
  </>
);
