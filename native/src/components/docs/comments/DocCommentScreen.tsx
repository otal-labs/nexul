import { docPlainText } from "@nexul/client-core/docComments";
import { useRouter } from "expo-router";
import { useMemo, useState } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { DocCommentLine } from "@/components/docs/comments/DocCommentLine";
import { DocCommentQuote } from "@/components/docs/comments/DocCommentQuote";
import { SelectableDocText } from "@/components/docs/SelectableDocText";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { KeyboardRoom } from "@/components/screen/KeyboardRoom";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { RecordSkeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useFetchDocComments, usePostDocComment } from "@/hooks/DocCommentHooks";
import { useFetchDoc } from "@/hooks/DocHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import type { Doc } from "@/models/Doc";

interface DocCommentScreenProps {
  docId: string;
  // Set to answer that comment; without it the screen starts a new comment on text the reader selects.
  replyTo?: string | undefined;
}

const Composer = ({ doc, replyTo }: { doc: Doc; replyTo?: string | undefined }) => {
  const router = useRouter();
  const { data } = useFetchDocComments(doc.id);
  const post = usePostDocComment(useCurrentWorkspaceId(), doc.id);
  const plain = useMemo(() => docPlainText(doc.body).trim(), [doc.body]);
  const [quote, setQuote] = useState("");
  const [body, setBody] = useState("");
  const root = replyTo ? data?.comments.find((c) => c.id === replyTo) : undefined;
  const replies = data?.comments.filter((c) => replyTo && c.reply_to === replyTo) ?? [];
  const ready = body.trim() !== "" && (!!replyTo || quote !== "");

  const send = () =>
    post.mutate({ body: body.trim(), ...(replyTo ? { replyTo } : { anchor: quote }) }, { onSuccess: () => router.back() });

  return (
    <Screen
      title={replyTo ? "Reply" : "Comment"}
      footer={
        <ActionButton
          permission="docs:thread"
          projectId={doc.project_id}
          verb="comment on docs"
          name={replyTo ? "Send reply" : "Post comment"}
          size="lg"
          className="flex-1"
          disabled={!ready}
          aria-busy={post.isPending}
          onPress={send}
        >
          <Text>{post.isPending ? "Sending…" : replyTo ? "Send reply" : "Post comment"}</Text>
        </ActionButton>
      }
    >
      <ScreenScroll>
        <RecordTitle title={replyTo ? "Reply" : "Comment"} eyebrow={doc.title} />
        <View className="gap-4 px-4">
          {!replyTo && (
            <View className="gap-1.5">
              <SectionHead className="min-h-0 px-1">Select the text</SectionHead>
              <SelectableDocText text={plain} onQuote={setQuote} />
              {quote === "" && <Text className="px-1 text-row text-muted-foreground">Hold a word, then drag the handles over the text you mean.</Text>}
              {quote !== "" && <DocCommentQuote text={quote} />}
            </View>
          )}
          {root && (
            <View className="gap-3 rounded-xl bg-card px-4 py-3.5">
              <DocCommentQuote text={root.anchor ?? ""} />
              {[root, ...replies].map((m) => (
                <DocCommentLine key={m.id} message={m} />
              ))}
            </View>
          )}
          <Textarea
            value={body}
            onChangeText={setBody}
            placeholder={replyTo ? "Reply" : "Comment on this text"}
            aria-label={replyTo ? "Reply" : "Comment"}
            numberOfLines={5}
          />
          {post.error && <ErrorDisplay error={post.error} className="px-1" />}
        </View>
      </ScreenScroll>
    </Screen>
  );
};

// Pushed from a doc: pick the text and write the comment, or answer a thread.
export const DocCommentScreen = ({ docId, replyTo }: DocCommentScreenProps) => {
  const { data: doc, error, isPending } = useFetchDoc(docId);
  return (
    <KeyboardRoom>
      {!doc && (
        <Screen title={replyTo ? "Reply" : "Comment"}>
          <ScreenScroll>
            {isPending && <RecordSkeleton message="Loading the doc" />}
            {error && <ErrorDisplay error={error} notFound="This doc doesn't exist or was deleted." />}
          </ScreenScroll>
        </Screen>
      )}
      {doc && <Composer doc={doc} replyTo={replyTo} />}
    </KeyboardRoom>
  );
};
