import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { getWithoutOwnerKey, stoppingDestinationsPath, withoutOwnerPath, type AccessReviewPage, type StoppingDestinations, type WithoutOwner } from "@nexul/client-core/accessReview";
import { hasPermission } from "@nexul/client-core/permissions";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useFetchMe } from "@/hooks/AuthHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getAccessReviewKey = "getAccessReview";

const reviewPage = (staleDays: number, offset: number) => api.get<AccessReviewPage>(`/api/auth/access-review?stale_days=${staleDays}&offset=${offset}`);

// Registers the frames that refetch the review; the screen reads it as pages under the same key.
defineQuery({
  key: getAccessReviewKey,
  fetch: reviewPage,
  refreshes: {
    "account.admitted": "all",
    "account.disabled": "all",
    "account.reactivated": "all",
    "account.removed": "all",
    "account.restored": "all",
    "account.profile_updated": "all",
    "workspace.member.added": "all",
    "workspace.member.removed": "all",
    "workspace.member.updated": "all",
    "role.updated": "all",
  },
});

// Pages in the server's order, stale first; Show more asks for the next page from where the last one ended.
export const useFetchAccessReview = (staleDays: number) =>
  useInfiniteQuery({
    queryKey: [getAccessReviewKey, staleDays],
    queryFn: ({ pageParam }) => reviewPage(staleDays, pageParam),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.has_more ? last.next_offset : undefined),
  });

// The review is for whoever reads every account, as Settings → Team → Review on the web.
export const useShowAccessReview = (): boolean => {
  const { data: me } = useFetchMe(true);
  return me?.instance_owner === true || hasPermission(me?.instance_permissions, "accounts:read");
};

const useAccountMutation = <T,>(request: (input: T) => Promise<unknown>) => {
  const client = useQueryClient();
  return useMutation({ mutationFn: request, onSuccess: () => client.invalidateQueries({ queryKey: [getAccessReviewKey] }) });
};

export const useUpdateAccountStatus = () =>
  useAccountMutation(
    requires("accounts:write", ({ id, status }: { id: string; status: "active" | "disabled" }) => api.patch(`/api/auth/accounts/${encodeURIComponent(id)}`, { status })),
  );

export const useRemoveAccount = () => useAccountMutation(requires("accounts:delete", (id: string) => api.delete(`/api/auth/accounts/${encodeURIComponent(id)}`)));

// Read each time the question opens and kept for no longer, so it names what is true then.
export const useWithoutOwner = (userId: string, enabled: boolean) =>
  useQuery({ queryKey: [getWithoutOwnerKey, userId], queryFn: () => api.get<WithoutOwner>(withoutOwnerPath(userId)), enabled, gcTime: 0, retry: false });

export const useStoppingDestinations = (userId: string, enabled: boolean) =>
  useQuery({ queryKey: ["getStoppingDestinations", userId], queryFn: () => api.get<StoppingDestinations>(stoppingDestinationsPath(userId)), enabled, gcTime: 0, retry: false });
