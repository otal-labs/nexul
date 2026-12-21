import { useState } from "react";
import { Plus } from "lucide-react";

import type { Conversation } from "@nexul/client-core/chat";

import { BotForm, type BotView } from "@/components/botwebhook/BotForm";
import { BotsFeed } from "@/components/botwebhook/BotsFeed";
import { DeletedBotsFold } from "@/components/botwebhook/DeletedBotsFold";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ActionButton } from "@/components/action/ActionButton";
import { useActionState } from "@/hooks/useActionState";
import { useFetchBotwebhooks } from "@/hooks/BotwebhookHooks";
import { BOT_CAP, botCredential, capNote } from "@nexul/client-core/botwebhook";
import { cn } from "@/lib/utils";

interface BotsSectionProps {
  conversation: Conversation;
  className?: string;
}

// The list, or one bot's detail view in its place; only an editor opens a bot, creates one, or sees the deleted ones.
export const BotsSection = ({ conversation, className }: BotsSectionProps) => {
  const editor = useActionState({ permission: "botwebhook:write" }).state === "live";
  const { data: bots, error, isPending } = useFetchBotwebhooks(conversation.id);
  const [view, setView] = useState<BotView | null>(null);
  const creating = editor && view?.id === "new";
  const open = editor ? bots?.find((bot) => bot.id === view?.id) : undefined;
  const full = (bots?.length ?? 0) >= BOT_CAP;

  return (
    <div className={cn("min-w-0", className)}>
      {(creating || open) && (
        <BotForm key={view?.id} conversationId={conversation.id} bot={open} note={view?.note} onNavigate={setView} />
      )}
      {!creating && !open && (
        <section aria-labelledby="bots-heading" className="space-y-2.5">
          <div className="flex items-baseline justify-between gap-2">
            <h3 id="bots-heading" className="text-sm font-medium">
              Bots
            </h3>
            {bots && (
              <span className="font-mono text-xs text-muted-foreground tabular-nums">
                {bots.length} of {BOT_CAP}
              </span>
            )}
          </div>
          <p className="text-sm text-muted-foreground">
            Outside tools post here through a webhook URL, and mail through an email bot's address. Anything that already posts to a Discord webhook works.
          </p>
          {isPending && <LoadingDisplay label="Loading bots…" className="p-4" />}
          {error && <ErrorDisplay error={error} title="Couldn't load bots." className="p-4" />}
          {bots && bots.length === 0 && <EmptyRow>No bots yet. Create one to post here from another tool.</EmptyRow>}
          {bots && bots.length > 0 && <BotsFeed bots={bots} onOpen={editor ? (bot) => setView({ id: bot.id }) : undefined} />}
          {bots && (
            <div className="space-y-1.5">
              <ActionButton
                permission="botwebhook:write"
                verb="create bots"
                icon={Plus}
                type="button"
                variant="outline"
                size="sm"
                className="w-full"
                disabled={full}
                onClick={() => setView({ id: "new" })}
              >
                New bot
              </ActionButton>
              {editor && full && <p className="text-xs text-muted-foreground">{capNote(conversation.kind)}</p>}
            </div>
          )}
          {editor && (
            <DeletedBotsFold
              conversationId={conversation.id}
              full={full}
              onRestored={(bot) => setView({ id: bot.id, note: `Restored with a new ${botCredential(bot)}.` })}
            />
          )}
        </section>
      )}
    </div>
  );
};
