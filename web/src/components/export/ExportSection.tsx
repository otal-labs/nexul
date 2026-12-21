import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ExportHistoryCard } from "@/components/export/ExportHistoryCard";
import { StartExportCard } from "@/components/export/StartExportCard";
import { useFetchExports } from "@/hooks/ExportHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { ExportState } from "@nexul/client-core/exports";

// The form to export a project, over the workspace's latest exports and their download links.
export const ExportSection = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: exports, error, isPending } = useFetchExports(workspaceId);
  const underWay = exports?.some((e) => e.state === ExportState.Queued) ?? false;

  return (
    <div className="space-y-6">
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {exports && <StartExportCard underWay={underWay} />}
      {exports && <ExportHistoryCard exports={exports} />}
    </div>
  );
};
