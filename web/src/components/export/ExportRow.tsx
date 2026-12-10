import { Download } from "lucide-react";

import { Button } from "@/components/ui/button";
import { SettingsStatus, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { useDownloadExport } from "@/hooks/ExportHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { formatBytes } from "@/models/Attachment";
import { ExportState, type Export } from "@/models/Export";
import { formatAheadTime, formatRelativeTime } from "@/utils/TimeUtility";

const tone: Record<ExportState, SettingsStatusTone> = { queued: "info", completed: "success", failed: "destructive", expired: "muted" };

const label: Record<ExportState, string> = { queued: "Exporting", completed: "Ready", failed: "Failed", expired: "Expired" };

const count = (n: number, one: string) => `${n.toLocaleString()} ${one}${n === 1 ? "" : "s"}`;

interface ExportRowProps {
  item: Export;
}

// One export: the project, how it stands, what it holds, and the download while it lasts.
export const ExportRow = ({ item }: ExportRowProps) => {
  const { data: projects } = useFetchProjects();
  const download = useDownloadExport();
  const project = projects?.find((p) => p.id === item.project_id)?.name ?? "A project";
  const { tickets, comments, docs, files } = item.counts;
  const held = `${count(tickets, "ticket")}, ${count(comments, "comment")}, ${count(docs, "doc")}, ${count(files, "file")} · ${formatBytes(item.size)}`;
  const detail = {
    queued: "Writing the zip",
    completed: item.expires_at ? `${held} · until ${formatAheadTime(item.expires_at)}` : held,
    failed: item.error,
    expired: held,
  }[item.state];
  const name = `${project}-export-${item.created_at.slice(0, 10)}.zip`;

  return (
    <li className="flex items-center gap-3 py-3">
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-baseline justify-between gap-3">
          <p className="min-w-0 truncate text-sm">{project}</p>
          <span className="shrink-0 text-xs text-muted-foreground">{formatRelativeTime(item.created_at)}</span>
        </div>
        <SettingsStatus tone={tone[item.state]} detail={detail}>
          {label[item.state]}
        </SettingsStatus>
      </div>
      {item.download_url && (
        <Button variant="outline" size="sm" loading={download.isPending} onClick={() => download.mutate({ url: item.download_url!, name })}>
          <Download aria-hidden />
          Download
        </Button>
      )}
    </li>
  );
};
