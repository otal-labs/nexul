import { z } from "zod";

import type { Botwebhook } from "@nexul/client-core/botwebhook";

import { formatRelativeTime } from "@/utils/TimeUtility";

// Mirrors the server's MaxNameLength.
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

export const botActivityLine = (bot: Botwebhook): string =>
  bot.last_post_at ? `Last post ${formatRelativeTime(bot.last_post_at)}` : "No posts yet";
