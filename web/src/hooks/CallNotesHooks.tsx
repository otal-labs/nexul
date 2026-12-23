import { useCallback, useSyncExternalStore } from "react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { Room } from "livekit-client";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type Live, type LiveFollower } from "@/lib/live";
import type { CallNotesState, SummaryDocFormData, Transcript, TranscriptReading } from "@/models/CallNotes";
import { modelServicePatch, type ModelService, type ModelServicePatch } from "@/models/ModelService";

export const getCallNotesKey = "callNotes";
export const getTranscriptsKey = "transcripts";
export const getTranscriptKey = "transcript";
export const getSpeechServiceKey = "speechService";

const LINES = 100;

// The connection this page is in the call with; a full reconnect is another one, which has to show the notice again.
export const useCallConnection = (room: Room): string => {
  const subscribe = useCallback(
    (changed: () => void) => {
      room.on("reconnected", changed);
      return () => void room.off("reconnected", changed);
    },
    [room],
  );
  return useSyncExternalStore(subscribe, () => room.localParticipant.sid);
};

// Whether notes are on in the call this page is in, and where its person stands in them; read again while the 15 seconds run.
export const useCallNotes = (conversationId: string, connection: string) =>
  useQuery({
    queryKey: [getCallNotesKey, conversationId, connection],
    queryFn: async () => (await api.get<CallNotesState>(`/api/call-notes/${conversationId}`, { params: { connection } })).data,
    refetchInterval: ({ state }) => (state.data?.running?.standing === "waiting" ? 5000 : false),
  });

const useCallNotesChange = <T,>(conversationId: string, connection: string, mutationFn: (input: T) => Promise<CallNotesState | undefined>, quiet = false) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: (state) => {
      if (state) client.setQueryData([getCallNotesKey, conversationId, connection], state);
      return state ? undefined : client.invalidateQueries({ queryKey: [getCallNotesKey, conversationId] });
    },
    onError: (error) => {
      if (!quiet) toast.error(errorMessage(error));
    },
  });
};

export const useSwitchCallNotes = (conversationId: string, connection: string) =>
  useCallNotesChange(conversationId, connection, async (on: boolean) => {
    if (on) {
      await requires("none", api.post(`/api/call-notes/${conversationId}`));
      return undefined;
    }
    await requires("none", api.delete(`/api/call-notes/${conversationId}`));
    return undefined;
  });

// Tells the server this page shows the notice, and that this notice says when an agent gets the transcript; until it does, nothing its person says is heard.
export const useSeenCallNotes = (conversationId: string, connection: string) =>
  useCallNotesChange(
    conversationId,
    connection,
    async (transcriptId: string) =>
      (await requires("none", api.post<CallNotesState>(`/api/call-notes/${conversationId}/seen`, { transcript_id: transcriptId, connection, summary_agent: true }))).data,
    true,
  );

export const useOptOutOfCallNotes = (conversationId: string, connection: string) =>
  useCallNotesChange(conversationId, connection, async () => {
    const { data } = await requires("none", api.post<CallNotesState>(`/api/call-notes/${conversationId}/opt-out`));
    if (data.may_remain) {
      toast.warning("A summary may still hold what you said", { description: "Somebody changed it in the meeting's call notes, so Nexul left it there. Ask the organiser to take it out." });
    }
    return data;
  });

export const useMeetingTranscripts = (meetingId: string) =>
  useQuery({
    queryKey: [getTranscriptsKey, meetingId],
    queryFn: async () => (await api.get<{ items: Transcript[] }>("/api/transcripts", { params: { meeting_id: meetingId } })).data.items,
  });

export const useTranscript = (id: string) =>
  useInfiniteQuery({
    queryKey: [getTranscriptKey, id],
    queryFn: async ({ pageParam }) => (await api.get<TranscriptReading>(`/api/transcripts/${id}`, { params: { limit: LINES, offset: pageParam } })).data,
    initialPageParam: 0,
    getNextPageParam: (last, pages) => {
      const read = pages.reduce((n, page) => n + page.lines.length, 0);
      return last.lines.length > 0 && read < last.total ? read : undefined;
    },
  });

export const useDeleteTranscript = (id: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async () => api.delete(`/api/transcripts/${id}`)),
    onSuccess: () => {
      client.removeQueries({ queryKey: [getTranscriptKey, id] });
      toast.success("Transcript deleted");
      return client.invalidateQueries({ queryKey: [getTranscriptsKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Writes the summary on the caller's own computer; its state arrives as a frame.
export const useSummarise = (id: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (start: boolean) =>
      start ? requires("none", api.post(`/api/transcripts/${id}/summary`)) : requires("none", api.delete(`/api/transcripts/${id}/summary`)),
    onSuccess: () => client.invalidateQueries({ queryKey: [getTranscriptKey, id] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Copies a summary into a new doc of a project, where To tickets via AI splits it.
export const useSummaryDoc = () =>
  useChange({
    mutationFn: requires("docs:write", async (input: SummaryDocFormData & { body: string }) => (await api.post<{ id: string }>("/api/docs/import", input)).data),
    refresh: [["getDocs"]],
  });

export const useSpeechService = () =>
  useQuery({
    queryKey: [getSpeechServiceKey],
    queryFn: async () => (await api.get<ModelService>("/api/instance/speech-service")).data,
  });

export const useSaveSpeechService = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async (patch: ModelServicePatch) => (await api.put<ModelService>("/api/instance/speech-service", patch)).data),
    onSuccess: (data) => client.setQueryData([getSpeechServiceKey], data),
  });
};

export const useRemoveSpeechService = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async () => api.delete("/api/instance/speech-service")),
    onSuccess: () => {
      toast.success("Speech to text removed");
      return client.invalidateQueries({ queryKey: [getSpeechServiceKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Sends a second of silence to the address as typed; nothing is saved.
export const useTestSpeechService = () =>
  requires("instance:write", async (_check: string, data: Record<string, string>) => {
    const { took_ms: took } = (await api.post<{ took_ms: number }>("/api/instance/speech-service/test", modelServicePatch(data))).data;
    return `Answered in ${took} ms`;
  });

interface CallNotesFrame {
  conversation_id: string;
  transcript_id: string;
}

const follow = ({ conversation_id: conversationId, transcript_id: id }: CallNotesFrame, { client }: Live) =>
  Promise.all([
    client.invalidateQueries({ queryKey: [getCallNotesKey, conversationId] }),
    client.invalidateQueries({ queryKey: [getTranscriptsKey] }),
    client.invalidateQueries({ queryKey: [getTranscriptKey, id] }),
  ]);

export const callNotesFollower: LiveFollower = {
  ...followEach(["call_notes.changed", "call_notes.ready"], follow),
  "instance.speech_service_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getSpeechServiceKey] }),
};
