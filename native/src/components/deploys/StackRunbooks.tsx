import { useRouter } from "expo-router";
import ChevronRight from "lucide-react-native/icons/chevron-right";
import FileText from "lucide-react-native/icons/file-text";
import { Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import type { Runbook } from "@nexul/client-core/deployStates";

import { Microheader } from "@/components/Microheader";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

// The team's steps for this stack, each opening its doc; linking and removing stay on the web.
export const StackRunbooks = ({ runbooks }: { runbooks: Runbook[] }) => {
  const router = useRouter();
  const [mutedForeground] = useCSSVariable(["--color-muted-foreground"]);
  return (
    <View className="gap-2">
      <Microheader className="px-1">Runbooks</Microheader>
      <View className="overflow-hidden rounded-xl border border-border bg-card">
        {runbooks.map((runbook, i) => (
          <Pressable
            key={runbook.doc_id}
            role="button"
            accessibilityLabel={`Runbook ${runbook.title}`}
            onPress={() => router.push(`/more/docs/${runbook.doc_id}`)}
            className={cn("min-h-14 flex-row items-start gap-3 px-4 py-3 active:bg-accent", i > 0 && "border-t border-border")}
          >
            <View className="pt-0.5">
              <FileText size={16} color={String(mutedForeground)} />
            </View>
            <View className="min-w-0 flex-1 gap-0.5">
              <Text className="text-body font-medium" numberOfLines={2}>
                {runbook.title}
              </Text>
              {runbook.snippet !== "" && (
                <Text className="text-row text-muted-foreground" numberOfLines={2}>
                  {runbook.snippet}
                </Text>
              )}
            </View>
            <View className="self-center">
              <ChevronRight size={16} color={String(mutedForeground)} />
            </View>
          </Pressable>
        ))}
      </View>
    </View>
  );
};
