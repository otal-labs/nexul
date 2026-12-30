import { useLocalSearchParams } from "expo-router";

import { DocPlaysScreen } from "@/components/docs/DocPlaysScreen";

export default function DocPlaysRoute() {
  const { docId, projectId } = useLocalSearchParams<{ docId: string; projectId: string }>();
  return <DocPlaysScreen docId={docId ?? ""} projectId={projectId ?? ""} />;
}
