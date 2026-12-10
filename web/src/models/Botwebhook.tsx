import { z } from "zod";

import type { ConversationKind } from "@nexul/client-core/chat";

import { formatRelativeTime } from "@/utils/TimeUtility";

// A conversation's poster, driven from outside through its webhook URL (internal/botwebhook/model.go).
export interface Botwebhook {
  id: string;
  conversation_id: string;
  name: string;
  // A base64 data URL; absent shows the Nexul glyph.
  avatar?: string;
  created_by: string;
  created_at: string;
  updated_at: string;
  last_post_at?: string;
  post_count: number;
  deleted_at?: string;
  deleted_by?: string;
  // Only for a viewer holding botwebhook:write.
  url?: string;
  // Why a live bot's posts are refused: "Stopped: bob can't post in #eng" while its creator may not post there.
  stopped?: string;
  // An email bot posts the mail sent to its address instead of what a URL receives; absent from older servers.
  kind?: BotKind;
  // An email bot's address, for a viewer holding botwebhook:write, absent while inbound mail is off.
  address?: string;
  // The addresses and @domains an email bot takes mail from; absent takes anyone who has the address.
  senders?: string[];
  dropped_last_hour?: number;
  // Mailed files left out past the size caps, in the hour since the first.
  files_left_out_last_hour?: number;
}

export type BotKind = "webhook" | "email";

export const isEmailBot = (bot: Botwebhook | undefined): boolean => bot?.kind === "email";

// What a bot is reached by, for the labels that name it.
export const botCredential = (bot: Botwebhook | undefined): string => (isEmailBot(bot) ? "address" : "URL");

// One sender per line or comma, as the server's allow-list stores them.
export const parseSenders = (text: string): string[] =>
  text
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean);

// Mirrors the server's MaxLive and MaxNameLength.
export const BOT_CAP = 10;
const MAX_NAME_LENGTH = 80;

// Names are unique per conversation among live bots, case-insensitively, so taken holds the other live bots' names.
export const botFormSchema = (taken: string[]) =>
  z.object({
    name: z
      .string()
      .trim()
      .min(1, "Give the bot a name.")
      .max(MAX_NAME_LENGTH, "Keep the name to 80 characters.")
      .refine((name) => !taken.some((other) => other.toLowerCase() === name.toLowerCase()), {
        error: (issue) => `Another bot here is called ${String(issue.input).trim()}.`,
      }),
    avatar: z.string(),
    kind: z.enum(["webhook", "email"]),
    senders: z.string(),
  });

export type BotFormData = z.infer<ReturnType<typeof botFormSchema>>;

export const capNote = (kind: ConversationKind): string =>
  `A ${kind === "channel" || kind === "voice_channel" ? "channel" : "conversation"} holds ten bots. Delete one to add another.`;

export const botActivityLine = (bot: Botwebhook): string =>
  bot.last_post_at ? `Last post ${formatRelativeTime(bot.last_post_at)}` : "No posts yet";
