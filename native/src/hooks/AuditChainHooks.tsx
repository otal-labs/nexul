import { useMutation } from "@tanstack/react-query";

import { walkAuditChain, type ChainReport } from "@nexul/client-core/auditChain";
import { hasPermission } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { useFetchMe } from "@/hooks/AuthHooks";

const page = (after?: number) => api.get<ChainReport>(after ? `/api/audit/verify?after=${after}` : "/api/audit/verify");

// A check is a point in time the person asks for, not a record to keep fresh, so it is a mutation, as on the web.
export const useCheckAuditChain = () => useMutation({ mutationFn: () => walkAuditChain(page) });

// The More row is for whoever may read the audit log; the server still answers the check for everyone else with a 403.
export const useShowAuditRow = (): boolean => {
  const { data: me } = useFetchMe(true);
  return me?.instance_owner === true || hasPermission(me?.instance_permissions, "audit:read");
};
