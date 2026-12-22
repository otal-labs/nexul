import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { z } from "zod";

import type { Backup } from "@nexul/client-core/backups";

import { errorMessage } from "@/api/client";
import { ActionButton } from "@/components/action/ActionButton";
import { FormInput } from "@/components/FormInput";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useRestoreBackup } from "@/hooks/BackupHooks";
import { inSentence } from "@/models/Schedule";
import { formatAheadTime } from "@/utils/TimeUtility";

const steps = [
  "Everything in this instance is replaced with this copy. What changed after it was taken is no longer in the instance: tickets, messages, uploads, sign-ins.",
  "The copy is downloaded and checked first. If a check fails, nothing changes.",
  "The server then restarts, for under a minute. This page reconnects by itself.",
  "The database from before the restore is kept on the server in data/backups, and can be restored the same way.",
];

type ConfirmForm = { confirm: string };

// The restore's confirmation: what will happen, in order, then the backup's own name typed back before the button wakes.
export const RestoreBackupDialog = ({ backup }: { backup: Backup }) => {
  const [open, setOpen] = useState(false);
  const restore = useRestoreBackup();
  const schema = z.object({ confirm: z.string().trim().refine((v) => v === backup.name, "Type the backup's name exactly") });
  const form = useForm<ConfirmForm>({ defaultValues: { confirm: "" }, resolver: zodResolver(schema) });
  const typed = useWatch({ control: form.control, name: "confirm" }).trim() === backup.name;

  const close = (next: boolean) => {
    setOpen(next);
    if (!next) form.reset();
  };

  const onRestore = async ({ confirm }: ConfirmForm) => {
    try {
      await restore.mutateAsync({ id: backup.id, confirm: confirm.trim() });
      close(false);
    } catch (err) {
      form.setError("root", { message: errorMessage(err) });
    }
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogTrigger asChild>
        <ActionButton permission="instance:restore" verb="restore the instance from a backup" type="button" variant="ghost" size="sm" aria-label={`Restore ${backup.name}`}>
          Restore
        </ActionButton>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Restore this backup</DialogTitle>
          <DialogDescription>{`Taken ${inSentence(formatAheadTime(backup.started_at))}.`}</DialogDescription>
        </DialogHeader>
        <form onSubmit={form.handleSubmit(onRestore)} className="space-y-4">
          <ol className="list-decimal space-y-1.5 pl-5 text-sm marker:text-muted-foreground">
            {steps.map((step) => (
              <li key={step}>{step}</li>
            ))}
          </ol>
          <p className="rounded-md bg-surface-2 px-2.5 py-1.5 font-mono text-xs break-all ring-1 ring-border">{backup.name}</p>
          <FormInput control={form.control} name="confirm" id={`restore-${backup.id}`} label="Type the backup's name to confirm" autoComplete="off" spellCheck={false} className="font-mono text-base" />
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
              Restore this backup
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
