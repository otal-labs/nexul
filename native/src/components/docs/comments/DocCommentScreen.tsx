import { docPlainText } from "@nexul/client-core/docComments";
import { useHeaderHeight } from "expo-router/react-navigation";
import { useRouter } from "expo-router";
import { useMemo, useState } from "react";
import { KeyboardAvoidingView, ScrollView, View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { DocCommentLine } from "@/components/docs/comments/DocCommentLine";
import { DocCommentQuote } from "@/components/docs/comments/DocCommentQuote";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SelectableDocText } from "@/components/docs/SelectableDocText";
import { Microheader } from "@/components/Microheader";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useFetchDoc } from "@/hooks/DocHooks";
import { useFetchDocComments, usePostDocComment } from "@/hooks/DocCommentHooks";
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
    <ScrollView contentContainerClassName="gap-4 px-4 pb-8 pt-3" keyboardShouldPersistTaps="handled">
      <Text role="heading" className="font-display text-screen-title-sm leading-[27px] text-foreground">
        {replyTo ? "Reply" : "Comment"}
      </Text>
      <Text numberOfLines={1} className="font-mono text-xs text-muted-foreground">
        {doc.title}
      </Text>
      {!replyTo && (
        <View className="gap-2">
          <Microheader>Select the text</Microheader>
          <SelectableDocText text={plain} onQuote={setQuote} />
          {quote === "" && <Text className="text-xs text-muted-foreground">Hold a word, then drag the handles over the text you mean.</Text>}
          {quote !== "" && <DocCommentQuote text={quote} />}
        </View>
      )}
      {root && (
        <View className="gap-3 rounded-xl border border-border bg-card px-4 py-3">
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
        className="min-h-24 text-body"
      />
      {post.error && <ErrorDisplay error={post.error} className="px-0" />}
      <ActionButton
        permission="docs:thread"
        projectId={doc.project_id}
        verb="comment on docs"
        name={replyTo ? "Send reply" : "Post comment"}
        disabled={!ready}
        aria-busy={post.isPending}
        onPress={send}
      >
        <Text>{post.isPending ? "Sending…" : replyTo ? "Send reply" : "Post comment"}</Text>
      </ActionButton>
    </ScrollView>
  );
};

// Pushed from a doc: pick the text and write the comment, or answer a thread.
export const DocCommentScreen = ({ docId, replyTo }: DocCommentScreenProps) => {
  const headerHeight = useHeaderHeight();
  const { data: doc, error, isPending } = useFetchDoc(docId);
  return (
    <KeyboardAvoidingView behavior="padding" keyboardVerticalOffset={headerHeight} className="flex-1 bg-background">
      {isPending && <LoadingDisplay message="Loading the doc" />}
      {error && <ErrorDisplay error={error} notFound="This doc doesn't exist or was deleted." />}
      {doc && <Composer doc={doc} replyTo={replyTo} />}
    </KeyboardAvoidingView>
  );
};
