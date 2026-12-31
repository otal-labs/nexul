import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, type RefObject } from "react";

import { messageTicketAudience } from "@nexul/client-core/messageTicket";
import { nameMax } from "@nexul/client-core/textLimits";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { RichTextEditor } from "@/components/doc/RichTextEditor";
import { createWithStagedFiles } from "@/components/doc/image/fileStage";
import { FoundInPill } from "@/components/ticket/FoundInPill";
import { offeredTicketTypes, selectTicketType, type TicketTypeForm } from "@/components/ticket/selectTicketType";
import { SimilarTickets } from "@/components/ticket/SimilarTickets";
import { CategoryPill, DocChip, PersonPill, TypePill } from "@/components/ticket/TicketMetadataPills";
import { dialogTitleInputClass } from "@/components/ticket/ticketFormPillStyles";
import { useFetchCategories } from "@/hooks/CategoryHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { ticketQuery, useCreateTicket, useTicketFromMessage, useUpdateTicket } from "@/hooks/TicketHooks";
import { useFetchProjectTicketTypes } from "@/hooks/TicketTypeHooks";
import { useFileStage } from "@/hooks/useFileStage";
import { isSendShortcut } from "@/lib/composing";
import type { Category } from "@/models/Category";
import type { Project } from "@/models/Project";
import type { SaveTicketFormData } from "@/models/Ticket";
import type { TicketType } from "@/models/TicketType";

interface CreateTicketFormProps {
  docId?: string;
  defaultProjectId?: string;
  defaultCategoryId?: string;
  // Report a bug: only the bug type is offered and the found-in pill shows; allowOriginUnknown adds its checkbox.
  bug?: boolean;
  allowOriginUnknown?: boolean;
  // Files this chat message, which the opener prefilled title and body from.
  messageId?: string;
}

const resolveActiveProjectId = (projectId: string, defaultProjectId: string, projects: Project[] | undefined) =>
  projectId || defaultProjectId || projects?.[0]?.id;

const isReferenceDataReady = (
  projects: Project[] | undefined,
  categories: Category[] | undefined,
  noProjects: boolean,
  ticketTypes: TicketType[] | undefined,
) => projects != null && categories != null && (noProjects || ticketTypes != null);

type SeedState = { seeded: boolean; projectId: string | null };

// First mount of a fresh dialog: seeds project/type/doc/category from the opening props.
const seedInitialValues = (
  form: TicketTypeForm,
  seedState: RefObject<SeedState>,
  props: {
    defaultProjectId: string;
    projects: Project[] | undefined;
    ticketTypes: TicketType[] | undefined;
    docId: string;
    defaultCategoryId: string;
  },
) => {
  const seededProjectId = (props.defaultProjectId || props.projects?.[0]?.id) ?? "";
  seedState.current = { seeded: true, projectId: seededProjectId };
  form.setValue("project_id", seededProjectId);
  selectTicketType(form, props.ticketTypes ?? [], props.ticketTypes?.[0]?.id ?? "");
  form.setValue("doc_id", props.docId);
  if (props.defaultCategoryId) form.setValue("category_id", props.defaultCategoryId);
};

// On a later project switch: re-seeds type and drops a category that belonged to the old project.
const reseedOnProjectSwitch = (
  form: TicketTypeForm,
  seedState: RefObject<SeedState>,
  projectId: string,
  ticketTypes: TicketType[] | undefined,
  categories: Category[] | undefined,
  categoryId: string | undefined,
) => {
  if (seedState.current.projectId === projectId) return;
  seedState.current.projectId = projectId;
  selectTicketType(form, ticketTypes ?? [], ticketTypes?.[0]?.id ?? "");
  const currentCategory = (categories ?? []).find((c) => c.id === categoryId);
  if (currentCategory && currentCategory.project_id !== projectId) form.setValue("category_id", "");
};

export const CreateTicketForm = ({
  docId = "",
  defaultProjectId = "",
  defaultCategoryId = "",
  bug = false,
  allowOriginUnknown = false,
  messageId,
}: CreateTicketFormProps) => {
  const { register, watch, setValue, getValues, formState, onSubmit, setLoading, submit } =
    useFormDialogContext<SaveTicketFormData>();
  const createTicket = useCreateTicket();
  const fileMessage = useTicketFromMessage();
  const updateTicket = useUpdateTicket();
  const client = useQueryClient();
  const stage = useFileStage();
  const { data: projects } = useFetchProjects();
  const { data: categories } = useFetchCategories();
  const projectId = watch("project_id");
  const categoryId = watch("category_id");
  const docIdValue = watch("doc_id");
  const activeProjectId = resolveActiveProjectId(projectId, defaultProjectId, projects);
  const { data: projectTypes } = useFetchProjectTicketTypes(activeProjectId);
  const ticketTypes = useMemo(() => projectTypes && offeredTicketTypes(projectTypes, bug), [projectTypes, bug]);

  const noProjects = projects != null && projects.length === 0;
  const ready = isReferenceDataReady(projects, categories, noProjects, ticketTypes);

  useEffect(() => {
    setLoading(!ready || noProjects);
  }, [ready, noProjects, setLoading]);

  // Gated on seedState, not `ready` alone — ready re-flips on a project switch and would stomp picks.
  const seedState = useRef<SeedState>({ seeded: false, projectId: null });
  useEffect(() => {
    if (!ready) return;
    if (!seedState.current.seeded) {
      seedInitialValues({ setValue, getValues }, seedState, { defaultProjectId, projects, ticketTypes, docId, defaultCategoryId });
      return;
    }
    reseedOnProjectSwitch({ setValue, getValues }, seedState, projectId, ticketTypes, categories, categoryId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready, projectId, ticketTypes]);

  const create = async (input: SaveTicketFormData, opened: SaveTicketFormData, body: string) => {
    if (!messageId) return createTicket.mutateAsync({ ...input, body });
    const { project_id, title, type_id, category_id, developer, tester } = input;
    const { ticket, joined } = await fileMessage.mutateAsync({
      message_id: messageId, project_id, title, type_id, category_id, developer, tester,
      // Left as it opened, the server quotes the message itself, cutting one too long to save.
      body: body === opened.body ? undefined : body,
    });
    // The ticket is one someone else filed, so nothing pasted here goes on it.
    if (joined) stage.clear();
    return ticket;
  };

  onSubmit(async (input, opened) => {
    const ticket = await createWithStagedFiles(stage, input.body, {
      create: (body) => create(input, opened, body),
      ownerOf: (created) => ({ ticket_id: created.id }),
      reload: (created) => client.fetchQuery({ ...ticketQuery(created.id), staleTime: 0 }),
      save: (created, now) => updateTicket.mutateAsync({ id: created.id, title: now.title, body: now.body, silent: true }),
    });
    return { id: ticket.id, ...input };
  });

  const projectCategories = (categories ?? []).filter((c) => c.project_id === projectId);
  const titleError = formState.errors.title?.message as string | undefined;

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
      {noProjects && (
        <NoDataDisplay message="Create a project first. Every ticket belongs to one." />
      )}
      {!noProjects && (
        <div className="space-y-3">
          <div>
            <input
              {...register("title")}
              autoFocus
              aria-label="Title"
              maxLength={nameMax}
              aria-invalid={titleError != null}
              placeholder="Ticket title"
              className={dialogTitleInputClass}
            />
            {titleError && (
              <p role="alert" className="mt-1 text-sm text-destructive">
                {titleError}
              </p>
            )}
          </div>
          <SimilarTickets projectId={activeProjectId} title={watch("title") ?? ""} />
          <div className="max-h-[40dvh] overflow-y-auto">
            <RichTextEditor
              compact
              stage={stage}
              value={watch("body")}
              onChange={(value) => setValue("body", value)}
              aria-label="Body"
            />
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <TypePill ticketTypes={ticketTypes ?? []} />
            <CategoryPill categories={projectCategories} />
            <PersonPill field="developer" label="Developer" />
            <PersonPill field="tester" label="Tester" />
            {bug && <FoundInPill allowUnknown={allowOriginUnknown} />}
            {docIdValue && <DocChip docId={docIdValue} />}
          </div>
          {messageId && (
            <p className="text-xs text-muted-foreground">
              Who wrote it and a link back here are added below the text.{" "}
              {messageTicketAudience(projects?.find((p) => p.id === projectId)?.name)}
            </p>
          )}
        </div>
      )}
    </div>
  );
};
