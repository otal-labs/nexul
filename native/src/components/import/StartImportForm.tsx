import { PHONE_IMPORT_SOURCES, type ImportField, type ImportSource } from "@nexul/client-core/imports";
import { useState } from "react";
import { View } from "react-native";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { PickerRow } from "@/components/PickerRow";
import { SettingsCard } from "@/components/SettingsCard";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useStartImport } from "@/hooks/ImportHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchProjectRepos } from "@/hooks/SecretScanHooks";

type Fields = { from?: (ImportField & { multiline?: boolean }) | undefined; credential?: ImportField | undefined };

// What each kind of source asks for, in the web form's words.
const fieldsFor = (source: ImportSource): Fields => {
  if (source.asks === "team")
    return {
      credential: { label: "API key", placeholder: "", hint: "A personal API key from Linear's security settings. It is deleted when the import ends." },
      from: { label: "Team", placeholder: "ENG", hint: "The team's key. Leave it empty when the API key reaches one team." },
    };
  if (source.asks === "pages")
    return {
      credential: { label: "Integration secret", placeholder: "", hint: "From an internal integration in Notion. It is deleted when the import ends." },
      from: {
        label: "Root pages",
        placeholder: "",
        hint: "Links to the pages to import, one per line; each becomes a folder. Leave it empty for every top page shared with the integration.",
        multiline: true,
      },
    };
  return { from: source.from, credential: source.credential };
};

const TextField = ({ field, value, onChange, secret }: { field: ImportField & { multiline?: boolean }; value: string; onChange: (v: string) => void; secret?: boolean | undefined }) => (
  <View className="gap-2">
    <Text className="px-1 text-sm font-medium">{field.label}</Text>
    <Input
      value={value}
      onChangeText={onChange}
      placeholder={field.placeholder}
      autoCapitalize="none"
      autoCorrect={false}
      spellCheck={false}
      secureTextEntry={secret === true}
      // A token is deleted when the import ends, so autofill must never offer to save it.
      {...(secret && { autoComplete: "off" as const, importantForAutofill: "no" as const })}
      multiline={field.multiline === true}
      className={field.multiline ? "h-auto min-h-24 py-3 font-mono text-sm" : ""}
      aria-label={field.label}
    />
    <Text className="px-1 text-xs text-muted-foreground">{field.hint}</Text>
  </View>
);

// Picks what to import and where; Scan only counts, so nothing is written until the scan is confirmed.
export const StartImportForm = () => {
  const [sourceId, setSourceId] = useState(PHONE_IMPORT_SOURCES[0]!.id);
  const [projectId, setProjectId] = useState("");
  const [picked, setPicked] = useState("");
  const [from, setFrom] = useState("");
  const [credential, setCredential] = useState("");
  const source = PHONE_IMPORT_SOURCES.find((s) => s.id === sourceId)!;
  const asksRepository = source.asks === "repository";
  const fields = fieldsFor(source);
  const projects = useFetchProjects();
  const repos = useFetchProjectRepos(asksRepository && projectId ? projectId : undefined);
  const start = useStartImport();
  // A project with one repository imports it; with several, the person names one.
  const repository = repos.data?.length === 1 ? repos.data[0]!.full_name : picked;
  const needs = [
    projectId === "" && "Pick a project",
    asksRepository && repos.data?.length === 0 && "Attach a repository to the project",
    asksRepository && repos.data && repos.data.length > 1 && repository === "" && "Pick a repository",
    !asksRepository && credential.trim() === "" && `Add the ${(fields.credential?.label ?? "token").replace(/^[A-Z](?![A-Z])/, (c) => c.toLowerCase())}`,
  ].find(Boolean);
  const ready = !needs && (!asksRepository || !!repos.data);

  const scan = () =>
    start.mutate(
      asksRepository
        ? { source: sourceId, project_id: projectId, from: repository }
        : { source: sourceId, project_id: projectId, from: from.trim(), credential: credential.trim() },
    );

  return (
    <View className="gap-6">
      <Text className="px-1 text-row text-muted-foreground">
        {"Another tool's records come in as tickets or docs. Scan writes nothing: it counts them and shows how people and statuses map."}
      </Text>
      <View className="gap-2">
        <SettingsCard title="Source">
          <View role="radiogroup" aria-label="Source">
            {PHONE_IMPORT_SOURCES.map((s) => (
              <PickerRow
                key={s.id}
                label={s.label}
                selected={s.id === sourceId}
                onPress={() => {
                  // A credential is one tool's, so it never carries over to another.
                  setSourceId(s.id);
                  setFrom("");
                  setCredential("");
                }}
              />
            ))}
          </View>
        </SettingsCard>
        <Text className="px-1 text-xs text-muted-foreground">{`${source.hint} A Slack export is uploaded from the web.`}</Text>
      </View>
      <View className="gap-2">
        <SettingsCard title="Project">
          {projects.error && <ErrorDisplay error={projects.error} />}
          <View role="radiogroup" aria-label="Project">
            {projects.data?.map((p) => (
              <PickerRow
                key={p.id}
                label={p.name}
                meta={p.prefix}
                selected={p.id === projectId}
                onPress={() => {
                  setProjectId(p.id);
                  setPicked("");
                }}
              />
            ))}
          </View>
        </SettingsCard>
        <Text className="px-1 text-xs text-muted-foreground">
          {source.asks === "pages" ? "Docs land in a folder per root page, made if the project lacks one." : "Tickets land in its columns; a status it lacks becomes a new column."}
        </Text>
      </View>
      {asksRepository && repos.error && <ErrorDisplay error={repos.error} className="px-0" />}
      {asksRepository && repos.data?.length === 0 && <EmptyRow message="This project has no repository. Attach one in its settings first." />}
      {asksRepository && repos.data?.length === 1 && (
        <SettingsCard>
          <FactRow first label="Repository">
            <Text className="shrink text-right font-mono text-xs">{repos.data[0]!.full_name}</Text>
          </FactRow>
        </SettingsCard>
      )}
      {asksRepository && repos.data && repos.data.length > 1 && (
        <SettingsCard title="Repository">
          <View role="radiogroup" aria-label="Repository">
            {repos.data.map((r) => (
              <PickerRow key={r.full_name} label={r.full_name} selected={r.full_name === picked} onPress={() => setPicked(r.full_name)} />
            ))}
          </View>
        </SettingsCard>
      )}
      {fields.from && <TextField field={fields.from} value={from} onChange={setFrom} />}
      {fields.credential && <TextField field={fields.credential} value={credential} onChange={setCredential} secret />}
      {start.error && <ErrorDisplay error={start.error} className="px-0" />}
      <View className="gap-2">
        <Button aria-busy={start.isPending} disabled={!ready || start.isPending} onPress={scan}>
          <Text>{start.isPending ? "Scanning…" : "Scan"}</Text>
        </Button>
        {needs && <Text className="px-1 text-xs text-muted-foreground">{`${needs} to scan.`}</Text>}
      </View>
    </View>
  );
};
