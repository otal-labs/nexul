import { importConfirmLabel, importFound, importFromFile, importSourceLabel, importStateLabel, ImportState, type Import } from "@nexul/client-core/imports";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { ImportFailures, ImportProgress, ImportStateDot } from "@/components/import/ImportParts";
import { Row } from "@/components/Row";
import { Well } from "@/components/Well";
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
        <Well title="Statuses">
          {statuses.map((s) => (
            <FactRow key={`${s.kind}:${s.name}`} label={s.name || KIND_NAME[s.kind] || s.kind}>
              <Text className="shrink text-right text-label">{`→ ${s.column}${s.new ? " · new column" : ""}`}</Text>
            </FactRow>
          ))}
        </Well>
      )}
      {people.length > 0 && (
        <Well title="People">
          {people.map((p) => (
            <FactRow key={p.login ?? p.email ?? p.username ?? p.name} label={p.login ?? p.email ?? p.username ?? p.name}>
              <Text className={p.member ? "shrink text-right text-label" : "text-label text-muted-foreground"}>{p.member ? `→ ${nameOf(p.member)}` : "Unmatched"}</Text>
            </FactRow>
          ))}
        </Well>
      )}
      {unmatched > 0 && (
        <Text className="px-1 text-label text-muted-foreground">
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
    <>
      <Well>
        <Row
          inset
          leading={<ImportStateDot state={imp.state} />}
          title={importStateLabel[imp.state]}
          sub={
            <Text numberOfLines={2} className="text-row text-muted-foreground">
              {[importSourceLabel(imp.source), from].filter(Boolean).join(" · ")}
            </Text>
          }
        />
        {imp.state === ImportState.Scanning && (
          <Text className="px-4 pb-3 pt-1 text-label text-muted-foreground">Counting what the source holds and who it names. This screen updates by itself.</Text>
        )}
        {ready && (
          <FactRow label="Found">
            <Text className="shrink text-right text-label">{importFound(imp.report)}</Text>
          </FactRow>
        )}
        {imp.state === ImportState.Importing && <ImportProgress imp={imp} />}
        {imp.report.failures.length > 0 && <ImportFailures imp={imp} />}
      </Well>
      {ready && <ScanSummary imp={imp} />}
      {(confirm.error ?? cancel.error) && <ErrorDisplay error={confirm.error ?? cancel.error} className="px-1" />}
      {ready && (
        <Button aria-busy={confirm.isPending} disabled={busy || imp.total === 0} onPress={() => confirm.mutate(imp.id)}>
          <Text>{importConfirmLabel(imp)}</Text>
        </Button>
      )}
      <Button variant="outline" aria-busy={cancel.isPending} disabled={busy} onPress={() => cancel.mutate(imp.id)}>
        <Text>Cancel import</Text>
      </Button>
      {ready && <Text className="px-1 text-row text-muted-foreground">Waits 24 hours to be confirmed, then cancels itself. What an earlier import brought in is skipped.</Text>}
    </>
  );
};
