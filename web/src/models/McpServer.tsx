import { z } from "zod";

import type { McpServer } from "@nexul/client-core/mcpServers";

export interface McpServerInput {
  name: string;
  url: string;
  header: string;
  key: string;
}

// The server checks the same rules; an http address works only on the instance's own network.
export const McpServerFormSchema = z.object({
  name: z.string().regex(/^[a-z][a-z0-9]{0,15}$/, "1 to 16 lower-case letters and digits, starting with a letter"),
  url: z
    .string()
    .trim()
    .refine((v) => /^https?:\/\/[^\s@]+$/.test(v), "A full address, with no user or password in it"),
  header: z.string().trim().min(1, "Authorization, or the header the server names"),
  key: z.string().trim(),
});

export const mcpServerFormValues: McpServerInput = { name: "", url: "", header: "Authorization", key: "" };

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
