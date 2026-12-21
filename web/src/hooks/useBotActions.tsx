import { useDeleteBotwebhook, useUpdateBotwebhook } from "@/hooks/BotwebhookHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { botCredential, isEmailBot, type Botwebhook } from "@nexul/client-core/botwebhook";

// Each resolves true once the change landed, so the caller can say what it did; a cancel or a refusal is false.
export const useBotActions = () => {
  const { open: confirm } = useConfirmationDialog();
  const update = useUpdateBotwebhook();
  const remove = useDeleteBotwebhook();

  const settled = (run: Promise<unknown>) =>
    run.then(
      () => true,
      () => false,
    );

  return {
    regenerate: async (bot: Botwebhook) => {
      const ok = await confirm({
        title: `Regenerate ${bot.name}'s ${botCredential(bot)}?`,
        message: isEmailBot(bot)
          ? "Mail to the old address is dropped without a reply from now on."
          : "Anything still posting to the old URL gets a 404 until it uses the new one.",
        confirmLabel: `Regenerate ${botCredential(bot)}`,
      });
      return ok && settled(update.mutateAsync({ bot, change: { regenerate: true } }));
    },
    remove: async (bot: Botwebhook) => {
      const ok = await confirm({
        title: `Delete ${bot.name}?`,
        message: `Anything sent to its ${botCredential(bot)} is refused. Its messages stay where they were posted, and you can restore it later with a new ${botCredential(bot)}.`,
        confirmLabel: "Delete bot",
      });
      return ok && settled(remove.mutateAsync(bot));
    },
    restore: (bot: Botwebhook) => settled(update.mutateAsync({ bot, change: { deleted: false } })),
  };
};
