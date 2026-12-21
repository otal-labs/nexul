import { importConfirmLabel, importFound, importFromFile, importSourceLabel, ImportState, type Import } from "@nexul/client-core/imports";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { ImportFailures, ImportProgress, ImportStateLine } from "@/components/import/ImportParts";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useCancelImport, useConfirmImport } from "@/hooks/ImportHooks";
import { usePersonNamer } from "@/hooks/PeopleHooks";

const KIND_NAME: Record<string, string> = { backlog: "Open", progress: "In progress", review: "In review", testing: "Testing", done: "Closed" };

// What the scan found and where it goes: each status's column, then each person's member.
const ScanSummary = ({ imp }: { imp: Import }) => {
  const nameOf = usePersonNamer(imp.workspace_id);
  const { statuses, people } = imp.report;
  const unmatched = people.filter((p) => !p.member).length;
  return (
    <>
      {statuses.length > 0 && (
        <SettingsCard title="Statuses">
          {statuses.map((s, i) => (
            <FactRow key={`${s.kind}:${s.name}`} first={i === 0} label={s.name || KIND_NAME[s.kind] || s.kind}>
              <Text className="shrink text-right text-row">{`→ ${s.column}${s.new ? " · new column" : ""}`}</Text>
            </FactRow>
          ))}
        </SettingsCard>
      )}
      {people.length > 0 && (
        <SettingsCard title="People">
          {people.map((p, i) => (
            <FactRow key={p.login ?? p.email ?? p.username ?? p.name} first={i === 0} label={p.login ?? p.email ?? p.username ?? p.name}>
              <Text className={p.member ? "shrink text-right text-row" : "text-row text-muted-foreground"}>{p.member ? `→ ${nameOf(p.member)}` : "Unmatched"}</Text>
            </FactRow>
          ))}
        </SettingsCard>
      )}
      {unmatched > 0 && (
        <Text className="px-1 text-row text-muted-foreground">
          {`${unmatched} ${unmatched === 1 ? "person matches" : "people match"} no member who can open the project; their tickets stay unassigned and name them in the body.`}
        </Text>
      )}
    </>
  );
};

// The open import, live: a scan under way, a scan to confirm within 24 hours, or records coming in.
export const ImportRunCard = ({ imp }: { imp: Import }) => {
  const confirm = useConfirmImport();
  const cancel = useCancelImport();
  const ready = imp.state === ImportState.Ready;
  const busy = confirm.isPending || cancel.isPending;
  const from = imp.from && !importFromFile(imp.source) ? imp.from : "";
  return (
    <View className="gap-6">
      <SettingsCard title="Running">
        <FactRow first label="Source">
          <Text className="shrink text-right text-row">{importSourceLabel(imp.source)}</Text>
        </FactRow>
        {from !== "" && (
          <FactRow label="From">
            <Text numberOfLines={2} className="shrink text-right font-mono text-xs">
              {from}
            </Text>
          </FactRow>
        )}
        <FactRow label="State">
          <ImportStateLine state={imp.state} />
        </FactRow>
        {imp.state === ImportState.Scanning && (
          <Text className="border-t border-border px-4 py-3 text-row text-muted-foreground">
            Counting what the source holds and who it names. This screen updates by itself.
          </Text>
        )}
        {ready && (
          <FactRow label="Found">
            <Text className="shrink text-right text-row">{importFound(imp.report)}</Text>
          </FactRow>
        )}
        {imp.state === ImportState.Importing && <ImportProgress imp={imp} />}
        {imp.report.failures.length > 0 && <ImportFailures imp={imp} />}
      </SettingsCard>
      {ready && <ScanSummary imp={imp} />}
      {(confirm.error ?? cancel.error) && <ErrorDisplay error={confirm.error ?? cancel.error} className="px-0" />}
      <View className="gap-2">
        {ready && (
          <Button aria-busy={confirm.isPending} disabled={busy || imp.total === 0} onPress={() => confirm.mutate(imp.id)}>
            <Text>{importConfirmLabel(imp)}</Text>
          </Button>
        )}
        <Button variant="outline" aria-busy={cancel.isPending} disabled={busy} onPress={() => cancel.mutate(imp.id)}>
          <Text>Cancel import</Text>
        </Button>
        {ready && <Text className="px-1 text-xs text-muted-foreground">Waits 24 hours to be confirmed, then cancels itself. What an earlier import brought in is skipped.</Text>}
      </View>
    </View>
  );
};
