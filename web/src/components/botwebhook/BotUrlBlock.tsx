import { isEmailBot, type Botwebhook } from "@nexul/client-core/botwebhook";
import { personLabel } from "@nexul/client-core/person";

import { BotUrlField } from "@/components/botwebhook/BotUrlField";
import { usePerson } from "@/hooks/PeopleHooks";
import { botActivityLine } from "@/models/Botwebhook";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface BotUrlBlockProps {
  bot: Botwebhook;
  /** Says what a regenerate or restore just did; nothing shows under the URL otherwise. */
  note?: string | undefined;
}

export const BotUrlBlock = ({ bot, note }: BotUrlBlockProps) => {
  const madeBy = personLabel(usePerson(bot.created_by));
  const email = isEmailBot(bot);
  const label = email ? "Mail address" : "Webhook URL";
  const value = email ? bot.address : bot.url;
  return (
    <>
      <div className="space-y-1.5">
        <p className="text-sm font-medium">{label}</p>
        {value && <BotUrlField label={`${bot.name}'s ${email ? "mail address" : "webhook URL"}`} url={value} />}
        {email && !value && <p className="text-xs text-muted-foreground">Inbound mail is off, so this bot has no address. An admin turns it on under Settings, Connectors, Email.</p>}
        {!!bot.dropped_last_hour && (
          <p className="text-xs text-muted-foreground">
            {bot.dropped_last_hour} {bot.dropped_last_hour === 1 ? "mail" : "mails"} dropped in the last hour
          </p>
        )}
        {!!bot.files_left_out_last_hour && (
          <p className="text-xs text-muted-foreground">
            {bot.files_left_out_last_hour} mailed {bot.files_left_out_last_hour === 1 ? "file" : "files"} left out in the last hour
          </p>
        )}
        {note && (
          <p role="status" className="text-xs text-muted-foreground">
            {note}
          </p>
        )}
      </div>
      <p className="text-xs break-words text-muted-foreground">
        {botActivityLine(bot)} · made by {madeBy} · created {formatRelativeTime(bot.created_at)}
      </p>
    </>
  );
};
