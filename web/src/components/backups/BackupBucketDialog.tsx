import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { useWatch } from "react-hook-form";

import { backupConfigured, type BackupSettings } from "@nexul/client-core/backups";

import { errorMessage } from "@/api/client";
import { ActionButton } from "@/components/action/ActionButton";
import { FormInput } from "@/components/FormInput";
import { SecretReferenceFieldTag } from "@/components/SecretReferenceFieldTag";
import { TickerRow } from "@/components/TickerRow";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useSaveBackupSettings, useVerifyBackupCheck } from "@/hooks/BackupHooks";
import { useRecordForm } from "@/hooks/useRecordForm";
import { useTicker } from "@/hooks/useTicker";
import { backupBucketFormSchema, backupBucketPatch, backupBucketValues, backupChecks, type BackupBucketFormData } from "@/models/Backup";

// Two beats, as a connector's: Verify ticks each check as its request lands; Confirm saves once every row is green.
export const BackupBucketDialog = ({ saved }: { saved: BackupSettings }) => {
  const editing = backupConfigured(saved);
  const [open, setOpen] = useState(false);
  const save = useSaveBackupSettings();
  const verifyCheck = useVerifyBackupCheck();
  const defaults = backupBucketValues(saved);
  const form = useRecordForm<BackupBucketFormData>({ values: defaults, resolver: zodResolver(backupBucketFormSchema(saved.secret_access_key_set)) });
  const { fresh, verified, verifying, verify, reset, outcomeFor } = useTicker(backupChecks, useWatch({ control: form.control }), verifyCheck);

  const onConfirm = async (data: BackupBucketFormData) => {
    try {
      await save.mutateAsync(backupBucketPatch(data));
      form.reset({ ...data, secret_access_key: "" });
      setOpen(false);
      reset();
    } catch (err) {
      form.setError("root", { message: errorMessage(err) });
    }
  };

  const close = (next: boolean) => {
    setOpen(next);
    if (!next) {
      form.reset(defaults);
      reset();
    }
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogTrigger asChild>
        <ActionButton permission="instance:write" verb="change the backup bucket" type="button" size="sm" variant={editing ? "outline" : "default"}>
          {editing ? "Change bucket" : "Set up a bucket"}
        </ActionButton>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{editing ? "Change the bucket" : "Set up a bucket"}</DialogTitle>
          <DialogDescription>Create the bucket and an access key in your storage first. Turn on the bucket's own encryption: the copies are not encrypted here.</DialogDescription>
        </DialogHeader>
        <form onSubmit={form.handleSubmit(verified ? onConfirm : verify)} className="space-y-4">
          <FormInput control={form.control} name="endpoint" id="backup_endpoint" label="Endpoint" placeholder="https://s3.example.com" autoComplete="off" className="text-base" />
          <div className="grid gap-4 sm:grid-cols-2">
            <FormInput control={form.control} name="bucket" id="backup_bucket" label="Bucket" placeholder="acme-backups" autoComplete="off" className="text-base" />
            <FormInput control={form.control} name="region" id="backup_region" label="Region" placeholder="Blank unless your storage needs it" autoComplete="off" className="text-base" />
          </div>
          <FormInput control={form.control} name="prefix" id="backup_prefix" label="Folder" placeholder="nexul/production" autoComplete="off" className="text-base" />
          <FormInput control={form.control} name="access_key_id" id="backup_access_key_id" label="Access key ID" autoComplete="off" className="text-base" />
          <FormInput
            control={form.control}
            name="secret_access_key"
            id="backup_secret_access_key"
            label="Secret access key"
            type="password"
            placeholder={saved.secret_access_key_set ? "Leave blank to keep the current key" : "A key, or op://vault/item/field"}
            trailing={<SecretReferenceFieldTag control={form.control} name="secret_access_key" />}
            autoComplete="new-password"
            data-1p-ignore="true"
            data-lpignore="true"
            className="text-base"
          />
          <ul className="space-y-2" aria-label="Checks">
            {backupChecks.map((c) => (
              <TickerRow key={c.key} label={c.label} why={c.why} outcome={outcomeFor(c.key)} />
            ))}
          </ul>
          {form.formState.errors.root && <p className="text-sm text-destructive">{form.formState.errors.root.message}</p>}
          <DialogFooter>
            <Button type="submit" loading={verifying || form.formState.isSubmitting}>
              {verified && "Confirm"}
              {!verified && (fresh ? "Verify again" : "Verify")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
