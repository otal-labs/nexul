import { useState } from "react";

import { IMPORT_SOURCES } from "@nexul/client-core/imports";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { ImportTextRow } from "@/components/import/ImportTextRow";
import { LinearImportRows } from "@/components/import/LinearImportRows";
import { NotionImportRows } from "@/components/import/NotionImportRows";
import { useStartImport } from "@/hooks/ImportHooks";
import { useFetchProjectRepos, useFetchProjects } from "@/hooks/ProjectHooks";

// Picks what to import and where; Scan only counts, so nothing is written until the scan is confirmed.
export const StartImportCard = () => {
  const [source, setSource] = useState(IMPORT_SOURCES[0]!.id);
  const [projectId, setProjectId] = useState("");
  const [picked, setPicked] = useState("");
  const [token, setToken] = useState("");
  const [pages, setPages] = useState("");
  const [team, setTeam] = useState("");
  const [link, setLink] = useState("");
  const [file, setFile] = useState<File | undefined>();
  const { data: projects } = useFetchProjects();
  const sourceInfo = IMPORT_SOURCES.find((s) => s.id === source);
  const asks = sourceInfo?.asks;
  const asksRepository = asks === "repository";
  const asksFile = asks === "file";
  const { data: repos } = useFetchProjectRepos(asksRepository && projectId ? projectId : undefined);
  const start = useStartImport();
  const sourceHint = sourceInfo?.hint;
  // A project with one repository imports it; with several, the person names one.
  const repository = repos?.length === 1 ? repos[0]!.full_name : picked;
  const ready = asksRepository
    ? projectId !== "" && !!repos && repos.length > 0 && repository !== ""
    : projectId !== "" && (asksFile ? !!file : token.trim() !== "");
  // What still holds Scan back, said under it one step at a time.
  const needs = [
    projectId === "" && "Pick a project",
    asksRepository && repos?.length === 0 && "Attach a repository to the project",
    asksRepository && repos && repos.length > 1 && repository === "" && "Pick a repository",
    asksFile && !file && "Choose the export",
    !asksRepository && !asksFile && token.trim() === "" && `Add the ${(sourceInfo?.credential?.label ?? "token").toLowerCase()}`,
  ].find(Boolean);
  const input = asksRepository
    ? { source, project_id: projectId, from: repository }
    : asksFile
      ? { source, project_id: projectId, from: "", file }
      : { source, project_id: projectId, from: { team, pages, link, repository: "", file: "" }[asks ?? "repository"].trim(), credential: token.trim() };

  return (
    <SettingsCard
      id="import-start"
      title="Import into a project"
      description="Another tool's records come in as tickets, docs or channels. Scan writes nothing: it counts them and shows how people and statuses map."
      footer={
        <>
          {needs && <SettingsHint>{needs} to scan.</SettingsHint>}
          <Button className="ml-auto" disabled={!ready} loading={start.isPending} onClick={() => start.mutate(input)}>
            Scan
          </Button>
        </>
      }
    >
      <SettingsRows>
        <SettingsRow label="Source" htmlFor="import-source" description={sourceHint}>
          <Select
            value={source}
            onValueChange={(id) => {
              // Several tools share these fields, and a credential typed for one must never be sent to another.
              setSource(id);
              setToken("");
              setLink("");
              setFile(undefined);
            }}
          >
            <SelectTrigger id="import-source" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {IMPORT_SOURCES.map((s) => (
                <SelectItem key={s.id} value={s.id}>
                  {s.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </SettingsRow>
        <SettingsRow
          label="Project"
          htmlFor="import-project"
          description={
            asks === "pages"
              ? "Docs land in a folder per root page, made if the project lacks one."
              : asksFile
                ? "Only its Owner may import; channels go to the whole workspace."
                : "Tickets land in its columns; a status it lacks becomes a new column."
          }
        >
          <Select
            value={projectId}
            onValueChange={(id) => {
              setProjectId(id);
              setPicked("");
            }}
          >
            <SelectTrigger id="import-project" className="w-full">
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
        {asks === "pages" && <NotionImportRows token={token} pages={pages} onToken={setToken} onPages={setPages} />}
        {asks === "team" && <LinearImportRows token={token} team={team} onToken={setToken} onTeam={setTeam} />}
        {sourceInfo?.from && <ImportTextRow id="import-from" field={sourceInfo.from} value={link} onChange={setLink} />}
        {asksFile && (
          <SettingsRow label="Export" htmlFor="import-file" description="The zip Slack's workspace export made, up to 2 GB.">
            <Input id="import-file" type="file" accept=".zip,application/zip" onChange={(e) => setFile(e.target.files?.[0])} />
          </SettingsRow>
        )}
        {sourceInfo?.credential && (
          <ImportTextRow id="import-credential" field={sourceInfo.credential} value={token} onChange={setToken} secret />
        )}
        {repos && repos.length === 0 && (
          <SettingsRow label="Repository" description="This project has no repository. Attach one in its settings first." />
        )}
        {repos && repos.length === 1 && (
          <SettingsRow label="Repository">
            <span className="font-mono text-sm">{repos[0]!.full_name}</span>
          </SettingsRow>
        )}
        {repos && repos.length > 1 && (
          <SettingsRow label="Repository" htmlFor="import-repository" description="The project has several; issues come from one.">
            <Select value={picked} onValueChange={setPicked}>
              <SelectTrigger id="import-repository" className="w-full">
                <SelectValue placeholder="Pick a repository" />
              </SelectTrigger>
              <SelectContent>
                {repos.map((r) => (
                  <SelectItem key={r.full_name} value={r.full_name} className="font-mono">
                    {r.full_name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </SettingsRow>
        )}
      </SettingsRows>
    </SettingsCard>
  );
};
