import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { z } from "zod";

import { errorMessage } from "@/api/client";
import { ActionButton } from "@/components/action/ActionButton";
import { FormInput } from "@/components/FormInput";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useDatabaseUsers, useRestoreDatabase } from "@/hooks/StackDatabaseHooks";
import { useStackActions } from "@/hooks/useStackActions";
import { inSentence } from "@/models/Schedule";
import type { Stack } from "@/models/Stack";
import type { DatabaseDump, DatabaseUsers, StackDatabase } from "@/models/StackDatabase";
import { formatAheadTime } from "@/utils/TimeUtility";

const usedBy = (users: DatabaseUsers | undefined): string => {
  if (!users) return "Whatever uses it";
  const names = users.stacks.map((s) => s.name);
  if (users.more > 0) names.push(`${users.more} more you can't see`);
  return names.length > 0 ? names.join(", ") : "Whatever uses it";
};

type ConfirmForm = { confirm: string };

interface RestoreDatabaseDialogProps {
  stack: Stack;
  database: StackDatabase;
  dump: DatabaseDump;
}

// What a restore does, in the order it does it, then the stack's name typed back before the button wakes.
export const RestoreDatabaseDialog = ({ stack, database, dump }: RestoreDatabaseDialogProps) => {
  const [open, setOpen] = useState(false);
  const restore = useRestoreDatabase(stack.id);
  const answer = useStackActions(stack);
  const users = useDatabaseUsers(stack.id, open).data;
  const schema = z.object({ confirm: z.string().trim().refine((v) => v === stack.name, "Type the stack's name exactly") });
  const form = useForm<ConfirmForm>({ defaultValues: { confirm: "" }, resolver: zodResolver(schema) });
  const typed = useWatch({ control: form.control, name: "confirm" }).trim() === stack.name;
  const taken = inSentence(formatAheadTime(dump.started_at));

  const steps = [
    `The backup is checked and loaded beside the live data. ${usedBy(users)} can go on working. The machine needs room for both.`,
    "What the database holds now is backed up, and that backup joins the list.",
    "The two are swapped, which ends every open connection. An app that reconnects by itself is back within seconds; restart one that does not.",
    "If anything fails before the swap, the database stays as it is.",
  ];

  const close = (next: boolean) => {
    setOpen(next);
    if (!next) form.reset();
  };

  const onRestore = async ({ confirm }: ConfirmForm) => {
    try {
      await restore.mutateAsync({ dumpId: dump.id, confirm: confirm.trim() });
      close(false);
    } catch (err) {
      form.setError("root", { message: errorMessage(err) });
    }
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogTrigger asChild>
        <ActionButton
          permission={["stacks:write", "deploys:write"]}
          projectId={stack.project_id || undefined}
          answer={answer("stacks:write", "deploys:write")}
          verb="restore this database"
          type="button"
          variant="ghost"
          size="sm"
          disabled={!!database.busy}
          aria-label={`Restore the backup taken ${taken}`}
        >
          Restore
        </ActionButton>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{`Restore ${stack.name}`}</DialogTitle>
          <DialogDescription>{`To the backup taken ${taken}. What was written since is replaced.`}</DialogDescription>
        </DialogHeader>
        <form onSubmit={form.handleSubmit(onRestore)} className="space-y-4">
          <ol className="list-decimal space-y-1.5 pl-5 text-sm marker:text-muted-foreground">
            {steps.map((step) => (
              <li key={step}>{step}</li>
            ))}
          </ol>
          <p className="text-sm text-muted-foreground">What apps write between the second step and the swap is in neither. Stop them first if that matters.</p>
          <FormInput control={form.control} name="confirm" id={`restore-${dump.id}`} label={`Type ${stack.name} to confirm`} autoComplete="off" spellCheck={false} className="font-mono text-base" />
          {form.formState.errors.root && (
            <p role="alert" className="text-sm text-destructive">
              {form.formState.errors.root.message}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => close(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="destructive" disabled={!typed} loading={form.formState.isSubmitting}>
              Restore
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
