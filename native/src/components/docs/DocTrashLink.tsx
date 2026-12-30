import { useRouter } from "expo-router";
import { View } from "react-native";

import { Row } from "@/components/Row";
import { Trash2 } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { useFetchDocTrash } from "@/hooks/DocTrashHooks";
import { useActionState } from "@/hooks/useActionState";

// The foot of the docs list: the way into the project's trash with how many it holds, for whoever may delete its docs.
export const DocTrashLink = ({ projectId }: { projectId: string }) => {
  const router = useRouter();
  const live = useActionState({ permission: "docs:delete", projectId, verb: "open the trash" }).state === "live";
  const { data } = useFetchDocTrash(projectId, live);
  if (!live) return null;
  return (
    <View>
      <View className="my-2 h-px bg-border" />
      <Row
        quiet
        chevron
        aria-label="Trash"
        leading={<Icon as={Trash2} className="size-[18px] text-muted-foreground" />}
        title="Trash"
        trailing={data && String(data.total)}
        onPress={() => router.push({ pathname: "/more/docs/trash", params: { projectId } })}
      />
    </View>
  );
};
