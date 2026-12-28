import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";

import type { AttachmentTrace } from "@nexul/client-core/attachmentTrace";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type LiveFollower } from "@/lib/live";
import { attachmentPath, type Attachment, type AttachmentOwner } from "@/models/Attachment";
import { csvDelimiter, parseCsv } from "@/utils/CsvUtility";

export const getAttachmentsKey = "getAttachments";
export const getAttachmentBlobKey = "getAttachmentBlob";
export const getAttachmentTextKey = "getAttachmentText";
export const getAttachmentTraceKey = "getAttachmentTrace";

export const csvPreviewRows = 100;
export const csvPreviewColumns = 50;

const fetchAttachments = async (owner: AttachmentOwner) => (await api.get<Attachment[]>("/api/attachments", { params: owner })).data;

export const useFetchAttachments = (owner: AttachmentOwner) =>
  useQuery({ queryKey: [getAttachmentsKey, owner], queryFn: () => fetchAttachments(owner) });

// A ticket's or a doc's list of files reads again when one is added or deleted, by whoever and wherever.
export const attachmentFollower: LiveFollower = followEach(
  ["attachment.added", "attachment.deleted"],
  ({ ticket_id, doc_id }: { ticket_id?: string; doc_id?: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getAttachmentsKey, ticket_id ? { ticket_id } : { doc_id }] }),
);

// True only when every id is one of the owner's own files and a member uploaded it, never a mailed or planted one.
export const useOwnsMemberFiles = (owner: AttachmentOwner | null, ids: string[]) =>
  useQuery({
    queryKey: [getAttachmentsKey, owner],
    queryFn: () => fetchAttachments(owner as AttachmentOwner),
    enabled: !!owner,
    select: (files) => ids.every((id) => files.some((file) => file.id === id && file.uploaded_by !== "")),
  });

// The raw call the editor's paste/drop path uses outside React; the hook below wraps it for buttons.
export const uploadAttachment = requires("docs:write", async (owner: AttachmentOwner, file: File, name?: string): Promise<Attachment> => {
  const form = new FormData();
  form.append("file", file);
  for (const [key, value] of Object.entries(owner)) form.append(key, value);
  if (name) form.append("name", name);
  return (await api.post<Attachment>("/api/attachments", form)).data;
});

export const useUploadAttachment = () =>
  useChange({
    mutationFn: ({ owner, file }: { owner: AttachmentOwner; file: File }) => uploadAttachment(owner, file),
    refresh: [[getAttachmentsKey]],
  });

export const useDeleteAttachment = () =>
  useChange({
    mutationFn: requires("docs:write", async (id: string) => {
      await api.delete(attachmentPath(id));
    }),
    refresh: [[getAttachmentsKey]],
    done: "Attachment deleted",
  });

// type relabels the bytes, since the server serves an SVG as text and the browser renders by the blob's type.
const fetchBlobUrl = async (src: string, type?: string): Promise<string> => {
  const blob = (await api.get<Blob>(src, { responseType: "blob" })).data;
  return URL.createObjectURL(type ? new Blob([blob], { type }) : blob);
};

// A bare <img src> can't send the Bearer token, so this renders from an object URL (ponytail: revoke on eviction).
// Not wanted yet, it fetches nothing but still gives bytes already here.
export const useAttachmentBlob = (src: string | null, type?: string, wanted = true) =>
  useQuery({
    queryKey: [getAttachmentBlobKey, src, type],
    queryFn: () => fetchBlobUrl(src ?? "", type),
    enabled: !!src && wanted,
    staleTime: Infinity,
    gcTime: Infinity,
  });

// The header and the first rows of a CSV or TSV file, however long it is.
export const useAttachmentCsv = (attachment: Attachment) =>
  useQuery({
    queryKey: [getAttachmentTextKey, attachment.id],
    queryFn: async () => (await api.get<string>(attachmentPath(attachment.id), { responseType: "text" })).data,
    select: (text) => parseCsv(text, csvDelimiter(attachment.name), csvPreviewRows + 1, csvPreviewColumns),
  });

// An attachment never changes after upload, so its text is fetched once.
export const useAttachmentText = (src: string | null) =>
  useQuery({
    queryKey: [getAttachmentTextKey, src],
    queryFn: async () => (await api.get<string>(src ?? "", { responseType: "text" })).data,
    enabled: !!src,
    staleTime: Infinity,
  });

export const downloadAttachment = (attachment: Attachment): Promise<void> => downloadFile(attachmentPath(attachment.id), attachment.name);

// Bytes come through the authenticated client, as useAttachmentBlob's do; a bare link would 401.
export const downloadFile = async (src: string, name: string): Promise<void> => {
  try {
    const url = await fetchBlobUrl(src);
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    a.click();
    URL.revokeObjectURL(url);
  } catch (error) {
    toast.error(errorMessage(error));
  }
};

// A trace's bytes never change, so its steps are read once, when someone opens them.
export const useAttachmentTrace = (src: string) =>
  useQuery({
    queryKey: [getAttachmentTraceKey, src],
    queryFn: async () => (await api.get<AttachmentTrace>(`${src}/trace`)).data,
    staleTime: Infinity,
  });
