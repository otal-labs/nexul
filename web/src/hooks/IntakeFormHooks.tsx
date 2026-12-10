import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";

export interface IntakeForm {
  project_id: string;
  title: string;
  public: boolean;
  url?: string;
}

export const getIntakeFormKey = "getIntakeForm";

export const useFetchIntakeForm = (projectId: string, enabled: boolean) =>
  useQuery({
    queryKey: [getIntakeFormKey, projectId],
    queryFn: async () => (await api.get<IntakeForm>(`/api/projects/${projectId}/intake-form`)).data,
    enabled: !!projectId && enabled,
  });

// Switching the form on mints a new address and off drops it, so the answer replaces what the card shows.
export const useSaveIntakeForm = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("tickets:publish", async (input: { title: string; public: boolean }) =>
      (await api.put<IntakeForm>(`/api/projects/${projectId}/intake-form`, input)).data,
    ),
    onSuccess: (form) => client.setQueryData([getIntakeFormKey, projectId], form),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A frame names the project, so only its form refetches.
export const intakeFormFollower: LiveFollower = followEach(["ticket.intake_form_changed"], ({ project_id }: { project_id: string }, { client }) =>
  client.invalidateQueries({ queryKey: [getIntakeFormKey, project_id] }),
);
