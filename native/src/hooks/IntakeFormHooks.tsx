import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { IntakeForm } from "@nexul/client-core/intakeForm";
import { requires } from "@nexul/client-core/requires";
import { pauseReads } from "@nexul/client-core/pausedReads";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getIntakeFormKey = "getIntakeForm";

// A frame names the project, so only its form refetches; it covers a switch, a new address and a new title.
const intakeFormQuery = defineQuery({
  key: getIntakeFormKey,
  fetch: (projectId: string) => api.get<IntakeForm>(`/api/projects/${projectId}/intake-form`),
  refreshes: { "ticket.intake_form_changed": { key: (p) => p.project_id } },
});

export const useFetchIntakeForm = (projectId: string, enabled: boolean) =>
  useQuery({ ...intakeFormQuery.options(projectId), enabled: enabled && projectId !== "" });

// Whether the instance trusts its proxy's forwarded addresses; read only by someone who could switch a form on.
export const useFetchProxyUntrusted = (enabled: boolean) =>
  useQuery({
    queryKey: ["getDocPublishing"],
    queryFn: () => api.get<{ proxy_untrusted: boolean }>("/api/docs/publishing"),
    enabled,
    select: (reach) => reach.proxy_untrusted,
  });

// The switch answers at once; the answer brings the new address (switching on mints one, off drops it), and a refusal puts it back.
export const useSaveIntakeForm = (projectId: string) => {
  const client = useQueryClient();
  const queryKey = [getIntakeFormKey, projectId];
  return useMutation({
    mutationFn: requires("tickets:publish", (input: { title: string; public: boolean }) =>
      api.put<IntakeForm>(`/api/projects/${projectId}/intake-form`, input),
    ),
    onMutate: async (input) => {
      const askAgain = await pauseReads(client, { queryKey });
      const previous = client.getQueryData<IntakeForm>(queryKey);
      client.setQueryData<IntakeForm>(queryKey, (form) => form && { ...form, ...input });
      return { previous, askAgain };
    },
    onError: (_error, _input, context) => client.setQueryData(queryKey, context?.previous),
    onSuccess: (form) => client.setQueryData(queryKey, form),
    onSettled: (_form, _error, _input, context) => context?.askAgain(),
  });
};
