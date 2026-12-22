import { View } from "react-native";

import type { DocsMirror } from "@nexul/client-core/docsMirror";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { Text } from "@/components/ui/text";
import { useFetchDocsMirror, usePushDocsMirror } from "@/hooks/DocsMirrorHooks";
import { cn } from "@/lib/utils";
import { formatSendTime } from "@/lib/time";

// Read-only but for Push now: setting the mirror up is an Owner's act in the web app, as on the status page.
export const DocsMirrorSection = ({ projectId }: { projectId: string }) => {
  const { data: mirror, error, isPending } = useFetchDocsMirror(projectId);
  const push = usePushDocsMirror(projectId);
  return (
    <View className="gap-2">
      <Microheader className="px-1">Docs in git</Microheader>
      {isPending && <LoadingDisplay message="Loading the docs mirror" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {mirror === null && <EmptyRow message="Not set up." />}
      {mirror && <MirrorCard mirror={mirror} />}
      {mirror?.error && mirror.enabled && <Text className="px-1 text-row text-destructive">Last push failed: {mirror.error}</Text>}
      {push.error && <ErrorDisplay error={push.error} className="px-0" />}
      {mirror?.enabled && (
        <ActionButton
          permission="docs:publish"
          projectId={projectId}
          verb="push docs"
          name="Push now"
          variant="outline"
          className="self-start"
          aria-busy={push.isPending}
          onPress={() => push.mutate()}
        >
          <Text>{push.isPending ? "Pushing…" : "Push now"}</Text>
        </ActionButton>
      )}
      {push.isSuccess && !mirror?.error && <Text className="px-1 text-row text-muted-foreground">Pushing docs now.</Text>}
      <Text className="px-1 text-row text-muted-foreground">Set it up in the web app, under Project settings, in Repositories.</Text>
    </View>
  );
};

const lastPush = (m: DocsMirror) => {
  if (!m.pushed_at) return "Not yet";
  return `${m.pushed_docs} ${m.pushed_docs === 1 ? "doc" : "docs"} · ${formatSendTime(m.pushed_at)}`;
};

const MirrorCard = ({ mirror }: { mirror: DocsMirror }) => (
  <View className="overflow-hidden rounded-xl border border-border bg-card">
    <FactRow first label="Mirror">
      <View className={cn("size-2 rounded-full", !mirror.enabled ? "bg-muted-foreground" : mirror.error ? "bg-destructive" : "bg-success")} />
      <Text className="text-row">{mirror.enabled ? "On" : "Off"}</Text>
    </FactRow>
    <FactRow label="Repository">
      <Text className="shrink text-right font-mono text-xs">{mirror.repository}</Text>
    </FactRow>
    <FactRow label="Folder">
      <Text className="shrink text-right font-mono text-xs">{mirror.path}</Text>
    </FactRow>
    <FactRow label="Branch">
      <Text className="shrink text-right font-mono text-xs">{mirror.branch}</Text>
    </FactRow>
    <FactRow label="Last push">
      <Text className="shrink text-right text-row">{lastPush(mirror)}</Text>
    </FactRow>
  </View>
);
