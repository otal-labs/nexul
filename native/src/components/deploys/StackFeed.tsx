import { useRouter } from "expo-router";
import ClipboardCheck from "lucide-react-native/icons/clipboard-check";
import { FlatList, Pressable } from "react-native";

import { DeployStatus } from "@nexul/client-core/deployStates";

import { StackRow } from "@/components/deploys/StackRow";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Icon } from "@/components/ui/icon";
import type { StackWithLatestDeploy } from "@/hooks/StackHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";

interface StackFeedProps {
  rows: StackWithLatestDeploy[];
  onSelect: (id: string) => void;
}

const fleetLine = (rows: StackWithLatestDeploy[]) => {
  const failing = rows.filter((r) => r.latest?.status === DeployStatus.Failed).length;
  const active = rows.filter((r) => r.latest?.status === DeployStatus.Running || r.latest?.status === DeployStatus.Pending).length;
  return [`${rows.length} ${rows.length === 1 ? "stack" : "stacks"}`, active > 0 && `${active} deploying`, failing > 0 && `${failing} failed`]
    .filter(Boolean)
    .join(" · ");
};

export const StackFeed = ({ rows, onSelect }: StackFeedProps) => {
  const workspace = useSelectedWorkspace();
  const router = useRouter();
  const catalog = (
    <Pressable
      role="button"
      aria-label="Catalog"
      onPress={() => router.push("/deploys/catalog")}
      className="size-11 items-center justify-center rounded-md border border-input active:bg-accent"
    >
      <Icon as={ClipboardCheck} size={18} className="text-muted-foreground" />
    </Pressable>
  );
  return (
    <FlatList
      data={rows}
      keyExtractor={(row) => row.stack.id}
      ListHeaderComponent={<ScreenHeader eyebrow={workspace?.name} title="Deploys" meta={fleetLine(rows)} action={catalog} />}
      contentContainerClassName="pb-6"
      renderItem={({ item }) => <StackRow stack={item.stack} latest={item.latest} onPress={() => onSelect(item.stack.id)} />}
    />
  );
};
