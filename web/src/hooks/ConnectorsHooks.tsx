import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";
import { isReferenceRefusal } from "@nexul/client-core/secretReference";

import { getInstallationsKey, getRepositoriesKey } from "@/hooks/RepositoryHooks";
import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { LiveFollower } from "@/lib/live";
import type { AppConfigStatus, ConnectorStatus, CredentialStatus, SecretManagers } from "@/models/Connectors";

const getConnectorsKey = "connectors";
const getConnectorAppConfigKey = "connector-app-config";

// The instance's app registration for one connector, secret excluded.
export const useFetchConnectorAppConfig = (id: string) =>
  useQuery({
    queryKey: [getConnectorAppConfigKey, id],
    queryFn: async () => (await api.get<AppConfigStatus>(`/api/connectors/${id}/app-config`)).data,
  });

export const useFetchConnectors = () =>
  useQuery({
    queryKey: [getConnectorsKey],
    queryFn: async () => (await api.get<ConnectorStatus[]>("/api/connectors")).data,
  });

// The secrets managers the server holds a token for, each with its state; readable by anyone who can read a connector.
export const useFetchSecretManagers = () =>
  useQuery({
    queryKey: [getConnectorsKey, "managers"],
    queryFn: async () => (await api.get<SecretManagers>("/api/connectors/managers")).data.managers,
  });

// Selects one connector's status from the shared list query, so callers never own credential state themselves.
export const useFetchConnectorStatus = (id: string) => {
  const query = useFetchConnectors();
  return { ...query, data: query.data?.find((entry) => entry.connector.id === id) };
};

// GitHub's connection decides which installations and repositories can be read.
export const connectorFollower: LiveFollower = {
  "connector.changed": ({ connector_id: id }: { connector_id: string }, { client }) =>
    Promise.all(
      [[getConnectorsKey], [getConnectorAppConfigKey, id], ...(id === "github" ? [[getInstallationsKey], [getRepositoriesKey]] : [])].map((queryKey) =>
        client.invalidateQueries({ queryKey }),
      ),
    ),
};

export const useStartConnectorOAuth = () =>
  useChange({
    mutationFn: async (id: string) =>
      (await api.get<{ url: string }>(`/api/connectors/${id}/oauth/start`)).data,
  });

// Read live by the connector's OAuthClient next use; the list refetch only flips app_configured so Connect appears.
export const useSetConnectorAppConfig = () => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: requires("connectors:write", async (payload: {
      id: string;
      client_id: string;
      client_secret: string;
      base_url: string;
      app_slug: string;
    }) =>
      (
        await api.put<AppConfigStatus>(`/api/connectors/${payload.id}/app-config`, {
          client_id: payload.client_id,
          client_secret: payload.client_secret,
          base_url: payload.base_url,
          app_slug: payload.app_slug,
        })
      ).data),
    onSuccess: (_, payload) => {
      toast.success("Connector app saved");
      void queryClient.invalidateQueries({ queryKey: [getConnectorsKey] });
      void queryClient.invalidateQueries({ queryKey: [getConnectorAppConfigKey, payload.id] });
    },
    // A refused secret reference shows under the client secret field, so it isn't toasted too.
    onError: (error) => {
      if (isReferenceRefusal(errorMessage(error))) return;
      toast.error(errorMessage(error));
    },
  });
};

// The key never comes back: the answer only says one is set (private_key_set).
export const useSetPrivateKey = () => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: requires("connectors:write", async (payload: { id: string; private_key: string }) =>
      (await api.put<AppConfigStatus>(`/api/connectors/${payload.id}/private-key`, { private_key: payload.private_key })).data),
    onSuccess: (status, payload) => {
      toast.success("Private key saved");
      queryClient.setQueryData([getConnectorAppConfigKey, payload.id], status);
      void queryClient.invalidateQueries({ queryKey: [getInstallationsKey] });
      void queryClient.invalidateQueries({ queryKey: [getRepositoriesKey] });
    },
  });
};

export const useRemovePrivateKey = () => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: requires("connectors:write", async (id: string) => (await api.delete<AppConfigStatus>(`/api/connectors/${id}/private-key`)).data),
    onSuccess: (status, id) => {
      toast.success("Private key removed");
      queryClient.setQueryData([getConnectorAppConfigKey, id], status);
      void queryClient.invalidateQueries({ queryKey: [getInstallationsKey] });
      void queryClient.invalidateQueries({ queryKey: [getRepositoriesKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// The verify error comes back as the request rejection, not a toast, so ConnectorCard renders it inline.
// Live provider check only; the dialog turns the result into a green light, so no toast here.
export const useVerifyManualCredentials = () =>
  useMutation({
    mutationFn: requires("connectors:write", async (payload: { id: string; fields: Record<string, string> }) => {
      await api.post(`/api/connectors/${payload.id}/manual/verify`, payload.fields);
    }),
  });

export const useSaveManualCredentials = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("connectors:write", async (payload: { id: string; fields: Record<string, string> }) =>
      (await api.post<CredentialStatus>(`/api/connectors/${payload.id}/manual`, payload.fields)).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getConnectorsKey] });
      toast.success("Connector connected");
    },
  });
};

export const useDisconnectConnector = () =>
  useChange({
    mutationFn: requires("connectors:write", async (id: string) => (await api.post(`/api/connectors/${id}/disconnect`)).data),
    refresh: [[getConnectorsKey]],
    done: "Connector disconnected",
  });
