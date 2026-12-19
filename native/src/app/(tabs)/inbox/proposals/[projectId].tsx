import { useLocalSearchParams } from "expo-router";

import { MemoryProposalsScreen } from "@/components/memory/MemoryProposalsScreen";

export default function MemoryProposalsRoute() {
  const { projectId } = useLocalSearchParams<{ projectId: string }>();
  return <MemoryProposalsScreen projectId={projectId ?? ""} />;
}
