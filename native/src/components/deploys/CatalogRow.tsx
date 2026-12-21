import { CATALOG_HEALTH_LABEL, SCORECARD_RULE_LABEL, type CatalogEntry, type CatalogHealth } from "@nexul/client-core/catalog";
import Layers from "lucide-react-native/icons/layers";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { StatusTile } from "@/components/StatusTile";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

const HEALTH_DOT: Record<CatalogHealth, string> = { ok: "bg-success", degraded: "bg-warning-mark", down: "bg-destructive" };

interface CatalogRowProps {
  entry: CatalogEntry;
  onOpen: () => void;
}

// The stack opens its page; the score beside it unfolds the rules it misses, so the gap is one tap from the list.
export const CatalogRow = ({ entry, onOpen }: CatalogRowProps) => {
  const [open, setOpen] = useState(false);
  const { score, total, failing } = entry.scorecard;
  const health = CATALOG_HEALTH_LABEL[entry.health];
  const scoreText = `${score}/${total}`;
  return (
    <View className="border-b border-border">
      <View className="flex-row items-center gap-3.5 px-5">
        <Pressable
          role="button"
          aria-label={`${entry.name}, ${health}`}
          onPress={onOpen}
          className="min-h-16 min-w-0 flex-1 flex-row items-center gap-3.5 py-3 active:opacity-70"
        >
          <StatusTile icon={Layers} dot={HEALTH_DOT[entry.health]} />
          <View className="min-w-0 flex-1 gap-0.5">
            <Text className="text-body font-medium" numberOfLines={1}>
              {entry.name}
            </Text>
            <Text className="text-xs text-muted-foreground" numberOfLines={1}>
              {`${health} · ${entry.owner || "No owner"}`}
            </Text>
          </View>
        </Pressable>
        {failing.length === 0 && (
          <Text aria-label={`Score ${score} of ${total}, every rule passes`} className="font-mono text-row text-success">
            {scoreText}
          </Text>
        )}
        {failing.length > 0 && (
          <Pressable
            role="button"
            aria-label={`Score ${score} of ${total}. ${open ? "Hide" : "Show"} the rules ${entry.name} misses`}
            aria-expanded={open}
            onPress={() => setOpen((v) => !v)}
            className={cn("min-h-11 min-w-14 items-center justify-center rounded-md border px-2.5", open ? "border-foreground" : "border-input active:bg-accent")}
          >
            <Text className="font-mono text-row">{scoreText}</Text>
          </Pressable>
        )}
      </View>
      {open && failing.length > 0 && (
        <View className="gap-1 px-5 pb-3 pl-[74px]">
          <Text className="text-xs font-medium text-muted-foreground">{`Misses ${failing.length} of ${total}`}</Text>
          {failing.map((rule) => (
            <Text key={rule} className="text-row">
              {SCORECARD_RULE_LABEL[rule]}
            </Text>
          ))}
        </View>
      )}
    </View>
  );
};
