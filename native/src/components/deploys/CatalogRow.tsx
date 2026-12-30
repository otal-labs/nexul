import { CATALOG_HEALTH_LABEL, SCORECARD_RULE_LABEL, type CatalogEntry, type CatalogHealth } from "@nexul/client-core/catalog";
import { memo, useState } from "react";
import { Pressable, View } from "react-native";

import { Dot } from "@/components/Dot";
import { Row } from "@/components/Row";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

const HEALTH_DOT: Record<CatalogHealth, string> = { ok: "bg-success", degraded: "bg-warning-mark", down: "bg-destructive" };

interface CatalogRowProps {
  entry: CatalogEntry;
  onOpen: (id: string) => void;
}

// The stack opens its page; the score beside it unfolds the rules it misses, so the gap is one tap from the list.
const CatalogRowView = ({ entry, onOpen }: CatalogRowProps) => {
  const [open, setOpen] = useState(false);
  const { score, total, failing } = entry.scorecard;
  const health = CATALOG_HEALTH_LABEL[entry.health];
  const scoreText = `${score}/${total}`;
  return (
    <View>
      <View className="flex-row items-center pr-5">
        <Row
          className="flex-1 pr-3"
          aria-label={`${entry.name}, ${health}`}
          leading={<Dot className={HEALTH_DOT[entry.health]} />}
          title={entry.name}
          sub={`${health} · ${entry.owner || "No owner"}`}
          onPress={() => onOpen(entry.id)}
        />
        {failing.length === 0 && (
          <Text aria-label={`Score ${score} of ${total}, every rule passes`} className="px-3.5 text-label font-medium tabular-nums text-success">
            {scoreText}
          </Text>
        )}
        {failing.length > 0 && (
          <Pressable
            role="button"
            aria-label={`Score ${score} of ${total}. ${open ? "Hide" : "Show"} the rules ${entry.name} misses`}
            aria-expanded={open}
            onPress={() => setOpen((v) => !v)}
            hitSlop={{ top: 6, bottom: 6 }}
            className={cn("min-h-8 min-w-13 items-center justify-center rounded-full px-3 active:opacity-60", open ? "bg-primary" : "bg-secondary")}
          >
            <Text className={cn("text-label font-medium tabular-nums", open && "text-primary-foreground")}>{scoreText}</Text>
          </Pressable>
        )}
      </View>
      {open && failing.length > 0 && (
        <View className="gap-1 pb-3 pl-[41px] pr-5">
          <Text className="text-row text-muted-foreground">{`Misses ${failing.length} of ${total}`}</Text>
          {failing.map((rule) => (
            <Text key={rule} className="text-label">
              {SCORECARD_RULE_LABEL[rule]}
            </Text>
          ))}
        </View>
      )}
    </View>
  );
};

export const CatalogRow = memo(CatalogRowView);
