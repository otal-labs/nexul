import { importFromFile, importOpen, importOutcome, importSourceLabel, importStateLabel, ImportState } from "@nexul/client-core/imports";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ImportFailures, ImportStateDot } from "@/components/import/ImportParts";
import { ImportRunCard } from "@/components/import/ImportRunCard";
import { StartImportForm } from "@/components/import/StartImportForm";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { When } from "@/components/When";
import { useFetchImports } from "@/hooks/ImportHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";

// The imports that have ended, newest first; their credentials are already gone.
const History = ({ imports }: { imports: NonNullable<ReturnType<typeof useFetchImports>["data"]> }) => {
  const { data: projects } = useFetchProjects();
  return (
    <Well title="Past imports">
      {imports.length === 0 && <Text className="px-4 pb-3 pt-1 text-label text-muted-foreground">None yet. An import is listed here once it ends.</Text>}
      {imports.map((imp) => {
        const project = projects?.find((p) => p.id === imp.project_id)?.name;
        return (
          <View key={imp.id}>
            <Row
              inset
              className="items-start"
              leading={
                <View className="pt-[7px]">
                  <ImportStateDot state={imp.state} />
                </View>
              }
              title={`${importSourceLabel(imp.source)}${imp.from && !importFromFile(imp.source) ? ` ${imp.from}` : ""}${project ? ` into ${project}` : ""}`}
              lines={2}
              sub={
                <>
                  <Text className="text-row text-soft-foreground">{importStateLabel[imp.state]}</Text>
                  <Text className="text-row text-muted-foreground">{importOutcome(imp)}</Text>
                </>
              }
              trailing={<When iso={imp.updated_at} />}
            />
            {imp.state !== ImportState.Cancelled && imp.report.failures.length > 0 && <ImportFailures imp={imp} />}
          </View>
        );
      })}
    </Well>
  );
};

// The workspace's one open import, or the form to start one, over the imports that have ended. Only its Owner gets here.
export const ImportScreen = () => {
  const { data: imports, error, isPending } = useFetchImports();
  const open = imports?.find(importOpen);
  return (
    <Screen title="Import">
      <ScreenScroll>
        <RecordTitle title="Import" meta="Tickets and docs from another tool" />
        {isPending && <Skeleton message="Loading imports" rows={5} />}
        {error && <ErrorDisplay error={error} />}
        <View className="gap-3.5 px-4">
          {open && <ImportRunCard imp={open} />}
          {imports && !open && <StartImportForm />}
          {imports && <History imports={imports.filter((imp) => !importOpen(imp))} />}
        </View>
      </ScreenScroll>
    </Screen>
  );
};
