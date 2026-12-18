import { useRouter } from "expo-router";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import Trash2 from "lucide-react-native/icons/trash-2";
import { Pressable } from "react-native";
import { useCSSVariable } from "uniwind";

import { Text } from "@/components/ui/text";
import { useActionState } from "@/hooks/useActionState";
import { useFetchDocTrash } from "@/hooks/DocTrashHooks";

// The foot of the docs list: the way into the project's trash with how many it holds, for whoever may delete its docs.
export const DocTrashLink = ({ projectId }: { projectId: string }) => {
  const router = useRouter();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const live = useActionState({ permission: "docs:delete", projectId, verb: "open the trash" }).state === "live";
  const { data } = useFetchDocTrash(projectId, live);
  if (!live) return null;
  return (
    <Pressable
      role="button"
      aria-label="Trash"
      onPress={() => router.push({ pathname: "/more/docs/trash", params: { projectId } })}
      className="mt-2 min-h-14 flex-row items-center gap-3.5 px-5 py-2.5 active:bg-accent"
    >
      <Trash2 size={18} color={String(muted)} />
      <Text className="flex-1 text-body text-muted-foreground">Trash</Text>
      {data && <Text className="font-mono text-xs text-muted-foreground">{data.total}</Text>}
      <ChevronRight size={16} color={String(muted)} />
    </Pressable>
  );
};
