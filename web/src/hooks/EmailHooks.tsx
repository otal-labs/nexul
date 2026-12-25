import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { ProjectMailAddress } from "@nexul/client-core/projectMail";
import type { MailLevel, MailPreference } from "@nexul/client-core/mailPreference";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import type { LiveFollower } from "@/lib/live";
import type { EmailSettings } from "@/models/Email";

export const getEmailSettingsKey = "getEmailSettings";
export const getProjectMailAddressKey = "getProjectMailAddress";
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

export interface InboundPatch {
  inbound_enabled?: boolean;
  inbound_address?: string;
  inbound_secret?: string;
  replies_enabled?: boolean;
}

export const useSetInbound = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("connectors:write", async (patch: InboundPatch) => (await api.patch<EmailSettings>("/api/email", patch)).data),
    onSuccess: (settings) => client.setQueryData([getEmailSettingsKey], settings),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useFetchProjectMailAddress = (projectId: string, enabled: boolean) =>
  useQuery({
    queryKey: [getProjectMailAddressKey, projectId],
    queryFn: async () => (await api.get<ProjectMailAddress>(`/api/projects/${projectId}/mail-address`)).data,
    enabled: enabled && !!projectId,
  });

export const useSetProjectMailAddress = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async (enabled: boolean) =>
      (await api.put<ProjectMailAddress>(`/api/projects/${projectId}/mail-address`, { enabled })).data),
    onSuccess: (address) => client.setQueryData([getProjectMailAddressKey, projectId], address),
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

// A rotated address names its project, so only that card refetches; a preference frame reaches only its owner.
export const emailFollower: LiveFollower = {
  "project.mail_address_changed": ({ project_id }: { project_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getProjectMailAddressKey, project_id] }),
  // The mail server's sign-in is a connector, and the settings say whether it is there.
  "connector.changed": ({ connector_id: id }: { connector_id: string }, { client }) =>
    id === "email" && client.invalidateQueries({ queryKey: [getEmailSettingsKey] }),
  "mail.settings_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getEmailSettingsKey] }),
  "mail.preference_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getMailPreferenceKey] }),
};
