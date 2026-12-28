import { useMemo, useState } from "react";

import { DocBodyView } from "@/components/doc/DocBodyView";
import { DocTitleField } from "@/components/doc/DocTitleField";
import { RichTextEditor } from "@/components/doc/RichTextEditor";
import { UnknownPartNotice } from "@/components/doc/UnknownPartNotice";
import { CloneMemoryDialog } from "@/components/memory/CloneMemoryDialog";
import { InterviewLengthMeter } from "@/components/memory/InterviewLengthMeter";
import { MemoryActionsMenu } from "@/components/memory/MemoryActionsMenu";
import { MemoryBehindNotice } from "@/components/memory/MemoryBehindNotice";
import { memoryFolderOptions } from "@/components/memory/memoryGroups";
import { MemorySections } from "@/components/memory/MemorySections";
import { MemorySettingsLine } from "@/components/memory/MemorySettingsLine";
import { MemoryWhenToUse } from "@/components/memory/MemoryWhenToUse";
import { useMemoryDraft } from "@/components/memory/useMemoryDraft";
import { PageHeader, stickyRailClass } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { useActionState } from "@/hooks/useActionState";
import { useEmbeddedCrumbs } from "@/hooks/useEmbeddedCrumbs";
import { useDiscardMemoryDraft, usePublishMemory } from "@/hooks/MemoryHistoryHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import { isInterviewMemory, type Memory } from "@/models/Memory";
import type { MemoryFields } from "@/stores/memoryDraftStore";
import { bodyToMarkdown, canEditBody } from "@/utils/RichtextUtility";

interface MemoryDetailProps {
  memory: Memory;
  onSave: (input: MemoryFields & { expected_version: number }) => void;
  onDelete: () => void;
  saving: boolean;
}

// No live collaboration, unlike DocDetail: a memory is saved whole, so a save names the version it started from.
export const MemoryDetail = ({ memory, onSave, onDelete, saving }: MemoryDetailProps) => {
  const { fields, changed, base, behind, edit, discard } = useMemoryDraft(memory);
  const { title, when_to_use: whenToUse, body } = fields;
  const [cloneOpen, setCloneOpen] = useState(false);
  const canWrite = useActionState({ permission: "memories:write", projectId: memory.project_id }).state === "live";
  const canPublish = useActionState({ permission: "memories:publish", projectId: memory.project_id }).state === "live";
  const publish = usePublishMemory(memory.id);
  const discardDraft = useDiscardMemoryDraft(memory.id);
  const wsPath = useWorkspacePath();
  const folder = memoryFolderOptions.find((o) => o.id === (memory.footer ? "footer" : "main"))?.name ?? "";
  const crumbs = useEmbeddedCrumbs([{ label: "Memories", to: wsPath("/memories") }, { label: folder }]);
  const known = useMemo(() => canEditBody(memory.body), [memory.body]);
  const interview = isInterviewMemory(memory);
  const interviewLength = useMemo(() => (interview ? bodyToMarkdown(body).length : 0), [interview, body]);

  return (
    <div className="@container mx-auto w-full max-w-5xl">
      <PageHeader
        crumbs={crumbs}
        actionsOn="crumbs"
        className="border-b-0 pb-0"
        title={<DocTitleField editable={canWrite} title={title} staticTitle={memory.title} onChange={(t) => edit({ title: t })} />}
        meta={<MemorySettingsLine memory={memory} />}
        actions={
          <>
            {canWrite && (changed || saving) && (
              <Button size="sm" className="h-7" loading={saving} disabled={!changed} onClick={() => onSave({ ...fields, expected_version: base })}>
                Save
              </Button>
            )}
            {canPublish && memory.unpublished_changes && memory.published_version > 0 && !changed && (
              <Button size="sm" variant="ghost" className="h-7" loading={discardDraft.isPending} onClick={() => discardDraft.mutate()}>
                Discard
              </Button>
            )}
            {canPublish && memory.unpublished_changes && !changed && (
              <Button size="sm" variant="outline" className="h-7" loading={publish.isPending} onClick={() => publish.mutate(memory.version)}>
                Publish
              </Button>
            )}
            <MemoryActionsMenu memory={memory} onClone={() => setCloneOpen(true)} onDelete={onDelete} />
          </>
        }
      />
      {cloneOpen && <CloneMemoryDialog memoryId={memory.id} open onClose={() => setCloneOpen(false)} />}
      {/* The rail needs 50rem: a 35rem body, the gap and its 13rem; spare width sits between the body and the rail. */}
      <div className="mt-6 @min-[50rem]:flex @min-[50rem]:justify-between @min-[50rem]:gap-8">
        <article className="min-w-0 max-w-[42rem] flex-1 space-y-6">
          {canWrite && behind && (
            <MemoryBehindNotice memory={memory} base={base} saving={saving} onLoadTheirs={discard} onSaveMine={() => onSave({ ...fields, expected_version: memory.version })} />
          )}
          <MemoryWhenToUse value={canWrite ? whenToUse : memory.when_to_use} editable={canWrite} onChange={(w) => edit({ when_to_use: w })} />
          {canWrite && !known && <UnknownPartNotice />}
          {canWrite && known && <RichTextEditor value={body} onChange={(b) => edit({ body: b })} aria-label="Body" attachTo={{ memory_id: memory.id }} />}
          {!(canWrite && known) && <DocBodyView body={memory.body} />}
          {interview && canWrite && interviewLength > 0 && (
            <div className="flex justify-end">
              <InterviewLengthMeter length={interviewLength} />
            </div>
          )}
          <div className="space-y-8 pt-2 @min-[50rem]:hidden">
            <MemorySections memoryId={memory.id} />
          </div>
        </article>
        <div className="hidden w-52 shrink-0 @min-[50rem]:block">
          <div className={cn(stickyRailClass, "-mr-2.5 -ml-2 flex flex-col gap-8 overflow-y-auto pl-2 [scrollbar-gutter:stable]")}>
            <MemorySections memoryId={memory.id} />
          </div>
        </div>
      </div>
    </div>
  );
};
