import { importStateLabel, ImportState, type Import } from "@nexul/client-core/imports";
import { View } from "react-native";

import { FactRow } from "@/components/FactRow";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

const DOT: Record<ImportState, string> = {
  scanning: "bg-info",
  ready: "bg-warning",
  importing: "bg-info",
  completed: "bg-success",
  failed: "bg-destructive",
  cancelled: "bg-muted-foreground",
};

export const ImportStateLine = ({ state }: { state: ImportState }) => (
  <>
    <View className={cn("size-2.5 rounded-full", DOT[state])} />
    <Text className="text-row">{importStateLabel[state]}</Text>
  </>
);

// The records that did not come in and why; past the first 200 only the count goes on.
export const ImportFailures = ({ imp }: { imp: Import }) => (
  <View className="border-t border-border px-4 py-3">
    <Text className="text-row font-medium">{`${imp.failed.toLocaleString()} did not come in`}</Text>
    {imp.failed > imp.report.failures.length && (
      <Text className="text-xs text-muted-foreground">{`The first ${imp.report.failures.length} are listed.`}</Text>
    )}
    {imp.report.failures.map((f) => (
      <View key={`${f.kind}:${f.source_id}`} className="pt-2">
        <Text numberOfLines={1} className="text-row">
          {f.title || f.source_id}
        </Text>
        <Text className="text-xs text-destructive">{f.error}</Text>
      </View>
    ))}
  </View>
);

export const ImportProgress = ({ imp }: { imp: Import }) => {
  const handled = imp.done + imp.failed;
  const share = imp.total > 0 ? Math.min(100, Math.round((handled / imp.total) * 100)) : 0;
  const detail = [imp.failed > 0 && `${imp.failed.toLocaleString()} failed`, imp.report.skipped > 0 && `${imp.report.skipped.toLocaleString()} already here`]
    .filter(Boolean)
    .join(" · ");
  return (
    <>
      <FactRow label="Handled">
        <Text className="font-mono text-row">{`${handled.toLocaleString()}/${imp.total.toLocaleString()}`}</Text>
      </FactRow>
      <View className="gap-2 px-4 pb-3">
        <View role="progressbar" aria-label="Import progress" aria-valuemin={0} aria-valuemax={imp.total} aria-valuenow={handled} className="h-1 overflow-hidden rounded-full bg-muted">
          <View className="h-full bg-brand" style={{ width: `${share}%` }} />
        </View>
        {detail !== "" && <Text className="text-xs text-muted-foreground">{detail}</Text>}
      </View>
    </>
  );
};
