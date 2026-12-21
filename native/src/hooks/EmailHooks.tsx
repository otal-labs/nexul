import type { MailLevel, MailPreference } from "@nexul/client-core/mailPreference";
import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getMailPreferenceKey = "getMailPreference";

// No frame names a preference: it is the viewer's own, so it is read again each time Your settings opens.
const mailPreferenceQuery = defineQuery({
  key: getMailPreferenceKey,
  fetch: () => api.get<MailPreference>("/api/email/preference"),
  refreshes: {},
});

export const useFetchMailPreference = () => useQuery(mailPreferenceQuery.options());

export const useSetMailPreference = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (patch: { address: string; level: MailLevel }) => api.put<MailPreference>("/api/email/preference", patch)),
    onSuccess: (preference) => client.setQueryData([getMailPreferenceKey], preference),
  });
};
