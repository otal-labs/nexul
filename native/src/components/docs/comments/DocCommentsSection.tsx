import { docBareText } from "@nexul/client-core/docComments";
import { useRouter } from "expo-router";
import { useMemo, useState } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { DocCommentCard } from "@/components/docs/comments/DocCommentCard";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useFetchDocComments } from "@/hooks/DocCommentHooks";
import type { Message } from "@/models/Chat";
import type { Doc } from "@/models/Doc";

const noReplies: Message[] = [];

// The doc's comment threads under its body: open ones first-class, resolved ones behind a toggle, and the way to a new one.
export const DocCommentsSection = ({ doc }: { doc: Doc }) => {
  const router = useRouter();
  const { data, error } = useFetchDocComments(doc.id);
  const [showResolved, setShowResolved] = useState(false);
  const docText = useMemo(() => docBareText(doc.body), [doc.body]);
  const comments = useMemo(() => data?.comments ?? [], [data]);
  const repliesOf = useMemo(() => {
    const byRoot = new Map<string, Message[]>();
    for (const c of comments) if (c.reply_to) byRoot.set(c.reply_to, [...(byRoot.get(c.reply_to) ?? []), c]);
    return byRoot;
  }, [comments]);
  const roots = comments.filter((c) => !!c.anchor && (showResolved || !c.resolved_at));
  const resolvedCount = comments.filter((c) => !!c.anchor && !!c.resolved_at).length;

  return (
    <View className="gap-2.5 px-4">
      <View className="flex-row items-center justify-between gap-2">
        <Microheader>Comments</Microheader>
        <ActionButton
          permission="docs:thread"
          projectId={doc.project_id}
          verb="comment on docs"
          name="Comment"
          variant="outline"
          size="sm"
          onPress={() => router.push({ pathname: "/more/docs/comment", params: { docId: doc.id } })}
        >
          <Text>Comment</Text>
        </ActionButton>
      </View>
      {error && <ErrorDisplay error={error} className="px-0" />}
      {data && roots.length === 0 && <Text className="text-xs text-muted-foreground">Press Comment, then select the text you mean.</Text>}
      {roots.map((c) => (
        <DocCommentCard key={c.id} docId={doc.id} projectId={doc.project_id} docText={docText} comment={c} replies={repliesOf.get(c.id) ?? noReplies} />
      ))}
      {resolvedCount > 0 && (
        <Button variant="ghost" size="sm" className="self-start" onPress={() => setShowResolved(!showResolved)}>
          <Text className="text-muted-foreground">{showResolved ? "Hide resolved" : `Show resolved (${resolvedCount})`}</Text>
        </Button>
      )}
    </View>
  );
};
