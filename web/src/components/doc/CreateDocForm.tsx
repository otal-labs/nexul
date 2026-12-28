import { useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import { nameMax } from "@nexul/client-core/textLimits";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { InlineNotice } from "@/components/InlineNotice";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { RichTextEditor } from "@/components/doc/RichTextEditor";
import { createWithStagedFiles } from "@/components/doc/image/fileStage";
import { dialogTitleInputClass } from "@/components/ticket/ticketFormPillStyles";
import { useFetchDocFolders } from "@/hooks/DocFolderHooks";
import { docQuery, useCreateDoc, useUpdateDoc } from "@/hooks/DocHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFileStage } from "@/hooks/useFileStage";
import { isSendShortcut } from "@/lib/composing";
import type { SaveDocFormData } from "@/models/Doc";
import { sitePath } from "@/models/DocFolder";

interface CreateDocFormProps {
  defaultProjectId?: string;
}

// The create-ticket dialog's shape: ProjectDialogHeader picks the project, then a borderless title over the body.
export const CreateDocForm = ({ defaultProjectId = "" }: CreateDocFormProps) => {
  const { register, formState, getValues, setValue, watch, onSubmit, setLoading, submit } =
    useFormDialogContext<SaveDocFormData>();
  const createDoc = useCreateDoc();
  const updateDoc = useUpdateDoc();
  const client = useQueryClient();
  const stage = useFileStage();
  const { data: projects } = useFetchProjects();
  const { data: folders } = useFetchDocFolders(watch("project_id"));
  // A published folder publishes what it holds, so the dialog says so before Create.
  const site = folders?.find((f) => f.id === watch("folder_id"))?.public;

  const ready = projects != null;
  const noProjects = ready && projects.length === 0;

  useEffect(() => {
    setLoading(!ready || noProjects);
  }, [ready, noProjects, setLoading]);

  // Seeds only an empty pick, so a refetch never undoes the header's choice.
  useEffect(() => {
    if (!ready || getValues("project_id")) return;
    setValue("project_id", (defaultProjectId || projects[0]?.id) ?? "");
  }, [ready, projects, defaultProjectId, getValues, setValue]);

  // A folder left over from the previous project pick files the doc in the picked project's default folder.
  onSubmit(async ({ folder_id, ...input }) => {
    const inProject = folders?.some((f) => f.id === folder_id) ?? false;
    const doc = await createWithStagedFiles(stage, input.body, {
      create: (body) => createDoc.mutateAsync(inProject ? { ...input, body, folder_id } : { ...input, body }),
      ownerOf: (created) => ({ doc_id: created.id }),
      reload: (created) => client.fetchQuery({ ...docQuery(created.id), staleTime: 0 }),
      save: (created, now) => updateDoc.mutateAsync({ id: created.id, title: now.title, body: now.body }),
    });
    return { id: doc.id, ...input };
  });

  const titleError = formState.errors.title?.message;

  return (
    <div
      className="space-y-3"
      // Capture: the body editor would otherwise take Mod-Enter as a line break before the form sees it.
      onKeyDownCapture={(e) => {
        if (isSendShortcut(e)) {
          e.preventDefault();
          e.stopPropagation();
          submit();
        }
      }}
    >
      {noProjects && <NoDataDisplay message="Create a project first. Every doc belongs to one." />}
      {!noProjects && (
        <div className="space-y-3">
          <div>
            <input
              {...register("title")}
              autoFocus
              aria-label="Title"
              maxLength={nameMax}
              aria-invalid={titleError != null}
              placeholder="Doc title"
              className={dialogTitleInputClass}
            />
            {titleError && (
              <p role="alert" className="mt-1 text-sm text-destructive">
                {titleError}
              </p>
            )}
          </div>
          {site && (
            <InlineNotice tone="warning" title="This doc will be public">
              Its folder is published, so anyone can read it at {sitePath(site)} once it's created.
            </InlineNotice>
          )}
          <div className="max-h-[40dvh] overflow-y-auto">
            <RichTextEditor compact stage={stage} value={watch("body")} onChange={(value) => setValue("body", value)} aria-label="Body" />
          </div>
        </div>
      )}
    </div>
  );
};
