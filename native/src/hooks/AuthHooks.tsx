import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { shouldReportTimezone } from "@nexul/client-core/calendar";
import { hasPermission } from "@nexul/client-core/permissions";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { grantsLess } from "@/lib/keptAnswers";
import { defineQuery } from "@/lib/liveQuery";
import type { Identity, MeResponse } from "@/models/User";

export const getMeKey = "getMe";
export const getIdentitiesKey = "getIdentities";

// Refetched on launch and every foreground, so a phone signed out from the web lands on first-run through the client's 401.
export const meQuery = defineQuery({
  key: getMeKey,
  fetch: () => api.get<MeResponse>("/api/auth/me"),
  refreshes: { "account.profile_updated": "all" },
  untilPushed: true,
  narrows: (before, after) =>
    (before.instance_owner === true && after.instance_owner !== true) || grantsLess(before.instance_permissions, after.instance_permissions),
});

export const useFetchMe = (signedIn: boolean) => useQuery({ ...meQuery.options(), enabled: signedIn });

// Whether to show what an instance permission opens; the server still answers the read for everyone else with a 403.
export const useHasInstancePermission = (permission: string): boolean => {
  const { data: me } = useFetchMe(true);
  return me?.instance_owner === true || hasPermission(me?.instance_permissions, permission);
};

// Reports the phone's zone once per person when it differs from the stored one, since due-date reminders fire at 09:00 there.
export const useReportTimezone = (signedIn: boolean) => {
  const { data: me } = useFetchMe(signedIn);
  const { mutate: report } = useMutation({
    mutationFn: requires("none", (timezone: string) => api.put("/api/auth/timezone", { timezone })),
  });
  const reportedFor = useRef<string>(undefined);

  useEffect(() => {
    if (!me || reportedFor.current === me.user.id) return;
    // Asking Java for the zone would hold up the first screen.
    const idle = requestIdleCallback(() => {
      const device = Intl.DateTimeFormat().resolvedOptions().timeZone;
      if (!shouldReportTimezone(me.user.timezone, device)) return;
      reportedFor.current = me.user.id;
      report(device);
    });
    return () => cancelIdleCallback(idle);
  }, [me, report]);
};

const identitiesQuery = defineQuery({
  key: getIdentitiesKey,
  fetch: () => api.get<{ identities: Identity[] }>("/api/auth/identities"),
  refreshes: {},
});

// Read-only on the phone: Profile shows these, linking/unlinking stays web-only for now.
export const useFetchIdentities = () => useQuery(identitiesQuery.options());
