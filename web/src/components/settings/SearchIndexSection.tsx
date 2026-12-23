import { ScanSearch, Trash2 } from "lucide-react";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { ModelServiceDialog } from "@/components/settings/ModelServiceDialog";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { useRemoveSearchIndex, useSaveSearchIndex, useSearchIndex, useTestSearchIndex } from "@/hooks/SearchIndexHooks";
import type { SearchIndex } from "@/models/SearchIndex";

const statusOf: Record<SearchIndex["state"], { tone: SettingsStatusTone; word: string }> = {
  off: { tone: "muted", word: "Off" },
  filling: { tone: "info", word: "Indexing" },
  ready: { tone: "success", word: "On" },
  full: { tone: "warning", word: "Full" },
  failing: { tone: "destructive", word: "Not answering" },
};

const sentence = (reason: string) => reason.charAt(0).toUpperCase() + reason.slice(1);

const count = (n: number) => n.toLocaleString("en");

// What each state means for someone searching, and what happens next.
const progressHint = (s: SearchIndex): string => {
  if (s.state === "failing") return `${sentence(s.problem ?? "")}. Search finds words as before, and Nexul keeps trying the address.`;
  if (s.state === "full") return "The index holds all it can. Tickets and docs past that are found by their words.";
  if (s.state === "filling") return "The rest are found by their words until their turn comes.";
  return "A ticket or doc that changes is sent again about 30 seconds after the last edit.";
};

const Progress = ({ index }: { index: SearchIndex }) => (
  <SettingsRow label="Indexed" description={progressHint(index)}>
    <div className="text-sm tabular-nums @[27rem]:text-right">
      <p>
        {count(index.indexed)} of {count(index.indexed + index.waiting + index.refused)}
      </p>
      {index.refused > 0 && <p className="text-xs text-muted-foreground">{count(index.refused)} refused by the address</p>}
    </div>
  </SettingsRow>
);

const TurnOffButton = () => {
  const remove = useRemoveSearchIndex();
  return (
    <ConfirmDestroyButton
      icon={Trash2}
      idleLabel="Turn off"
      confirmLabel="Turn off and delete the index"
      labelled
      loading={remove.isPending}
      onConfirm={() => remove.mutate()}
      gate={{ permission: "instance:write", verb: "turn search by meaning off" }}
    />
  );
};

const SearchIndexBody = ({ index }: { index: SearchIndex }) => {
  const save = useSaveSearchIndex();
  const test = useTestSearchIndex();
  return (
    <SettingsRows>
      <SettingsRow
        label="Address"
        description="While this is on, the title and text of every ticket and doc, and what people and their agents search for, are sent to this address. Chat, files and memories are not."
      >
        <div className="flex w-full flex-wrap items-center justify-end gap-x-3 gap-y-2">
          {index.on && (
            <span className="min-w-0 text-right">
              <span className="block font-mono text-xs break-all">{index.model}</span>
              <span className="block text-xs break-all text-muted-foreground">{index.url}</span>
            </span>
          )}
          <ModelServiceDialog
            id="search_index"
            saved={index}
            title="Search by meaning"
            modelPlaceholder="nomic-embed-text"
            testWhy="One word is sent, and a vector must come back."
            onTest={test}
            onSave={save.mutateAsync}
          >
            An embedding model at an address that speaks the OpenAI format: your own, such as Ollama, or a paid one. Every ticket and doc is sent there once now, and again when it changes.
          </ModelServiceDialog>
        </div>
      </SettingsRow>
      {index.on && <Progress index={index} />}
    </SettingsRows>
  );
};

// The Owner's card: it says where text goes before it offers to send any.
export const SearchIndexSection = () => {
  const { data, isPending, error } = useSearchIndex();
  return (
    <SettingsCard
      id="search-index"
      title="Search by meaning"
      description="Find tickets and docs by what they say, in other words than theirs."
      icon={ScanSearch}
      aside={data && <SettingsStatus tone={statusOf[data.state].tone}>{statusOf[data.state].word}</SettingsStatus>}
      footer={data?.on ? <TurnOffButton /> : undefined}
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && <SearchIndexBody index={data} />}
    </SettingsCard>
  );
};
