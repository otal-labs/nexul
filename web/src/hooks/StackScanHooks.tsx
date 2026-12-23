import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type LiveFollower } from "@/lib/live";
import type { ImageScans, StackScan } from "@/models/StackScan";

export const getStackScanKey = "getStackScan";
export const getImageScansKey = "getImageScans";

export const FINDING_PAGE = 50;

export const useFetchStackScan = (stackId: string, accepted: boolean) =>
  useInfiniteQuery({
    queryKey: [getStackScanKey, stackId, accepted],
    queryFn: async ({ pageParam }) => (await api.get<StackScan>(`/api/stacks/${stackId}/scan`, { params: { limit: FINDING_PAGE, offset: pageParam, accepted } })).data,
    initialPageParam: 0,
    getNextPageParam: (last) => last.findings.next_offset || undefined,
  });

export const useScanStack = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async () => api.post(`/api/stacks/${stackId}/scan`)),
    refresh: [[getStackScanKey, stackId]],
    done: "Scan asked for",
  });

export const useAcceptFinding = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async ({ id, reason }: { id: string; reason: string }) => api.put(`/api/stacks/${stackId}/findings/${id}/acceptance`, { reason })),
    refresh: [[getStackScanKey, stackId]],
  });

export const useReopenFinding = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async (id: string) => api.delete(`/api/stacks/${stackId}/findings/${id}/acceptance`)),
    refresh: [[getStackScanKey, stackId]],
  });

export const useFetchImageScans = () =>
  useQuery({
    queryKey: [getImageScansKey],
    queryFn: async () => (await api.get<ImageScans>("/api/instance/image-scans")).data,
  });

export const useSetImageScans = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async (enabled: boolean) => (await api.put<ImageScans>("/api/instance/image-scans", { enabled })).data),
    onSuccess: (data) => client.setQueryData([getImageScansKey], data),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const stackScanFollower: LiveFollower = {
  ...followEach(["stack.scan_completed", "stack.findings_changed"], ({ stack_id }: { stack_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getStackScanKey, stack_id] }),
  ),
  "instance.image_scans_changed": (_payload: unknown, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getImageScansKey] }), client.invalidateQueries({ queryKey: [getStackScanKey] })]),
  // The tab says while no runner is there to scan.
  ...followEach(["runner.connected", "runner.disconnected"], (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getStackScanKey] })),
};
