import { useState } from "react";
import { BookOpenIcon, PlusIcon, Unlink } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { DocPickerList } from "@/components/doc/DocPickerList";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { StackRunbookRow } from "@/components/stack/StackRunbookRow";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useSetStackRunbook } from "@/hooks/StackHooks";
import { useStackActions } from "@/hooks/useStackActions";
import type { StackWithBranches } from "@/models/Stack";

// Mirrors the server's cap, so the picker closes before it would be refused.
const MAX_RUNBOOKS = 5;

interface StackRunbooksCardProps {
  stack: StackWithBranches;
}

// Links docs of the stack's project; removing one unlinks it and leaves the doc as it is.
export const StackRunbooksCard = ({ stack }: StackRunbooksCardProps) => {
  const [open, setOpen] = useState(false);
  const answer = useStackActions(stack);
  const setRunbook = useSetStackRunbook(stack.id);
  const runbooks = stack.runbooks ?? [];
  const gate = { permission: "stacks:write" as const, projectId: stack.project_id || undefined, answer: answer("stacks:write"), verb: "change this stack's runbooks" };
  const full = runbooks.length >= MAX_RUNBOOKS;

  const pick = (docId: string) => {
    setOpen(false);
    setRunbook.mutate({ docId, linked: true });
  };

  return (
    <SettingsCard
      id="runbooks"
      title="Runbooks"
      icon={BookOpenIcon}
      description={
        stack.project_id
          ? "Docs of this project with the team's steps for this stack. Crash tickets name them, and an agent reads them first. A step is text: nothing in it runs by itself."
          : "Needs a project"
      }
      footer={
        <>
          <p className="text-xs text-muted-foreground">{full && `${MAX_RUNBOOKS} is the most a stack holds.`}</p>
          {!!stack.project_id && (
            <Popover open={open} onOpenChange={setOpen}>
              <PopoverTrigger asChild>
                <ActionButton {...gate} size="sm" variant="outline" icon={PlusIcon} disabled={full || setRunbook.isPending}>
                  Add runbook
                </ActionButton>
              </PopoverTrigger>
              <PopoverContent align="end" className="w-72 max-w-[calc(100vw-2rem)] p-1.5">
                <DocPickerList projectId={stack.project_id} excludeIds={runbooks.map((r) => r.doc_id)} onSelect={pick} />
              </PopoverContent>
            </Popover>
          )}
        </>
      }
    >
      {runbooks.length === 0 && <EmptyRow flush>No runbooks yet.</EmptyRow>}
      {runbooks.length > 0 && (
        <EnterList className={settingsListClass}>
          {runbooks.map((runbook) => (
            <StackRunbookRow key={runbook.doc_id} runbook={runbook}>
              <ConfirmDestroyButton
                gate={gate}
                icon={Unlink}
                idleLabel="Remove"
                label={`Remove ${runbook.title} from this stack's runbooks`}
                labelled
                disabled={setRunbook.isPending}
                onConfirm={() => setRunbook.mutate({ docId: runbook.doc_id, linked: false })}
              />
            </StackRunbookRow>
          ))}
        </EnterList>
      )}
    </SettingsCard>
  );
};
