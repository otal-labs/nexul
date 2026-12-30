import type { MailLevel, MailPreference } from "@nexul/client-core/mailPreference";
import { requires } from "@nexul/client-core/requires";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";

export const getMailPreferenceKey = "getMailPreference";

// The preference is the viewer's own; its frame reaches only their devices, a change from the mail's link included.
const mailPreferenceQuery = defineQuery({
  key: getMailPreferenceKey,
  fetch: () => api.get<MailPreference>("/api/email/preference"),
  refreshes: { "mail.preference_changed": "all" },
  kept: false,
});

export const useFetchMailPreference = () => useQuery(mailPreferenceQuery.options());

export const useSetMailPreference = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (patch: { address: string; level: MailLevel }) => api.put<MailPreference>("/api/email/preference", patch)),
    onSuccess: (preference) => client.setQueryData([getMailPreferenceKey], preference),
  });
};
