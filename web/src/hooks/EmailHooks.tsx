import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { EmailSettings, MailLevel, MailPreference } from "@/models/Email";

export const getEmailSettingsKey = "getEmailSettings";
export const getMailPreferenceKey = "getMailPreference";

export const useFetchEmailSettings = () =>
  useQuery({
    queryKey: [getEmailSettingsKey],
    queryFn: async () => (await api.get<EmailSettings>("/api/email")).data,
  });

export const useSetMailOn = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("connectors:write", async (enabled: boolean) => (await api.patch<EmailSettings>("/api/email", { enabled })).data),
    onSuccess: (settings) => {
      client.setQueryData([getEmailSettingsKey], settings);
      toast.success(settings.enabled ? "Mail is on" : "Mail is off");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSendTestMail = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("connectors:write", async (to: string) => api.post("/api/email/test", { to })),
    onSuccess: (_, to) => toast.success(`Test mail sent to ${to}`),
    // A send keeps or clears the last failure the Email row shows.
    onSettled: () => client.invalidateQueries({ queryKey: [getEmailSettingsKey] }),
  });
};

export const useFetchMailPreference = () =>
  useQuery({
    queryKey: [getMailPreferenceKey],
    queryFn: async () => (await api.get<MailPreference>("/api/email/preference")).data,
  });

export const useSetMailPreference = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (patch: { address: string; level: MailLevel }) => (await api.put<MailPreference>("/api/email/preference", patch)).data),
    onSuccess: (pref) => client.setQueryData([getMailPreferenceKey], pref),
  });
};

export const useUnsubscribe = () =>
  useMutation({
    mutationFn: requires("none", async (token: string) => api.post("/api/email/unsubscribe", { token })),
  });

export const useSendInvitation = () =>
  useMutation({
    mutationFn: requires("members:write", async ({ id, token, email }: { id: string; token: string; email: string }) =>
      api.post(`/api/invitations/${encodeURIComponent(id)}/send`, { token, email })),
    onSuccess: (_, { email }) => toast.success(`Invitation sent to ${email}`),
  });
