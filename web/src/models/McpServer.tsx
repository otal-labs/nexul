import { z } from "zod";

import type { McpServer } from "@nexul/client-core/mcpServers";

// How Nexul gets into a server: with a key it keeps, or as a person who signs in there in the browser.
export type McpServerAuth = "key" | "sign_in";

export interface McpServerFormData {
  name: string;
  url: string;
  auth: McpServerAuth;
  header: string;
  key: string;
  client_id: string;
  client_secret: string;
}

export interface McpServerInput {
  name: string;
  url: string;
  sign_in?: boolean;
  header?: string;
  key?: string;
  client_id?: string;
  client_secret?: string;
}

// The server checks the same rules; an http address works only on the instance's own network.
export const McpServerFormSchema = z.object({
  name: z.string().regex(/^[a-z][a-z0-9]{0,15}$/, "1 to 16 lower-case letters and digits, starting with a letter"),
  url: z
    .string()
    .trim()
    .refine((v) => /^https?:\/\/[^\s@]+$/.test(v), "A full address, with no user or password in it"),
  auth: z.enum(["key", "sign_in"]),
  header: z.string().trim().min(1, "Authorization, or the header the server names"),
  key: z.string().trim(),
  client_id: z.string().trim(),
  client_secret: z.string().trim(),
});

export const mcpServerFormValues: McpServerFormData = { name: "", url: "", auth: "key", header: "Authorization", key: "", client_id: "", client_secret: "" };

export const mcpServerInputOf = ({ name, url, auth, header, key, client_id, client_secret }: McpServerFormData): McpServerInput =>
  auth === "key" ? { name, url, header, key } : { name, url, sign_in: true, client_id, client_secret };

export interface McpServerPatch {
  enabled?: boolean;
  key?: string;
}

export interface McpToolChoice {
  name: string;
  on: boolean;
  hash: string;
}

// What the review opens with: each tool as it was, so a new one is on only once someone switches it on.
export const toolChoices = (server: McpServer): McpToolChoice[] =>
  (server.tools ?? []).map((t) => ({ name: t.name, on: t.on, hash: t.hash }));

// What the browser comes back from a server's sign-in page with.
export interface McpSignInBack {
  state: string;
  code: string;
  iss: string;
  error: string;
}

export const mcpSignInBackOf = (params: URLSearchParams): McpSignInBack => ({
  state: params.get("state") ?? "",
  code: params.get("code") ?? "",
  iss: params.get("iss") ?? "",
  error: params.get("error") ?? "",
});
