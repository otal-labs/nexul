import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { AutomationDryRun, AutomationDryRunEvents, AutomationDryRunRequest } from "@/models/AutomationDryRun";

// Past the longest the server waits: 25 seconds for the host to fetch it, 50 for its report.
const DRY_RUN_TIMEOUT_MS = 90_000;

// The topics a version names and the newest events of them the viewer may read; read again at each opening, since events keep coming.
export const useFetchDryRunEvents = (automationId: string, versionId: string | undefined) =>
  useQuery({
    queryKey: ["getAutomationDryRunEvents", automationId, versionId],
    queryFn: async () =>
      (await api.get<AutomationDryRunEvents>(`/api/automations/${automationId}/dry-run/events`, { params: { version_id: versionId } })).data,
    enabled: !!versionId,
    staleTime: 0,
  });

// Runs a version on one event with every write listed and none made; the answer lives on the mutation.
export const useDryRunAutomation = (automationId: string) =>
  useMutation({
    mutationFn: requires("automations:write", async (request: AutomationDryRunRequest) =>
      (await api.post<AutomationDryRun>(`/api/automations/${automationId}/dry-run`, request, { timeout: DRY_RUN_TIMEOUT_MS })).data),
    onError: (error) => toast.error(errorMessage(error)),
  });
