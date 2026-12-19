import { useLocalSearchParams } from "expo-router";

import { DocScreen } from "@/components/docs/DocScreen";
import type { DocView } from "@/hooks/useDocView";

const sides: DocView[] = ["questions", "changes"];

export default function DocRoute() {
  const { id, view } = useLocalSearchParams<{ id: string; view?: string }>();
  return <DocScreen docId={id ?? ""} openedOn={sides.find((side) => side === view) ?? "doc"} />;
}
