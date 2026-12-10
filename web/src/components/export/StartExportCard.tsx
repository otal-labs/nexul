import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { useStartExport } from "@/hooks/ExportHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";

interface StartExportCardProps {
  underWay: boolean;
}

// Picks the project to export; the zip is written in the background and listed below once it's ready.
export const StartExportCard = ({ underWay }: StartExportCardProps) => {
  const [projectId, setProjectId] = useState("");
  const { data: projects } = useFetchProjects();
  const start = useStartExport();
  const needs = (underWay && "Wait for the export under way") || (projectId === "" && "Pick a project");

  return (
    <SettingsCard
      id="export-start"
      title="Export a project"
      description="A zip of its tickets, comments, docs and files, as you can read them. Only you can download it, for 24 hours."
      footer={
        <>
          {needs && <SettingsHint>{needs} to export.</SettingsHint>}
          <Button className="ml-auto" disabled={!!needs} loading={start.isPending} onClick={() => start.mutate(projectId)}>
            Export
          </Button>
        </>
      }
    >
      <SettingsRows>
        <SettingsRow label="Project" htmlFor="export-project" description="Tickets and comments as NDJSON, docs as markdown, files in folders, and a manifest.">
          <Select value={projectId} onValueChange={setProjectId}>
            <SelectTrigger id="export-project" className="w-full">
              <SelectValue placeholder="Pick a project" />
            </SelectTrigger>
            <SelectContent>
              {projects?.map((p) => (
                <SelectItem key={p.id} value={p.id}>
                  {p.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </SettingsRow>
      </SettingsRows>
    </SettingsCard>
  );
};
