import { useLocalSearchParams } from "expo-router";

import { DocCommentScreen } from "@/components/docs/comments/DocCommentScreen";

export default function DocCommentRoute() {
  const { docId, replyTo } = useLocalSearchParams<{ docId: string; replyTo?: string }>();
  return <DocCommentScreen docId={docId ?? ""} replyTo={replyTo} />;
}
