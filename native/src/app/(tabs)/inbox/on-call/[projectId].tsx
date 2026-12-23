import { useLocalSearchParams } from "expo-router";

import { OnCallScreen } from "@/components/oncall/OnCallScreen";

export default function OnCallRoute() {
  const { projectId } = useLocalSearchParams<{ projectId: string }>();
  return <OnCallScreen projectId={projectId ?? ""} />;
}
