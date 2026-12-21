import { useLocalSearchParams } from "expo-router";

import { ApprovalsScreen } from "@/components/approvals/ApprovalsScreen";

export default function ApprovalsRoute() {
  const { tokenId } = useLocalSearchParams<{ tokenId: string }>();
  return <ApprovalsScreen tokenId={tokenId ?? ""} />;
}
