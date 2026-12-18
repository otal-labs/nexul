import { useLocalSearchParams } from "expo-router";

import { DocTrashScreen } from "@/components/docs/DocTrashScreen";

export default function DocTrashRoute() {
  const { projectId } = useLocalSearchParams<{ projectId: string }>();
  return <DocTrashScreen projectId={projectId ?? ""} />;
}
