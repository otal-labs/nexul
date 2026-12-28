import { zodResolver } from "@hookform/resolvers/zod";
import { useState, type ReactNode } from "react";
import { useWatch } from "react-hook-form";

import { errorMessage } from "@/api/client";
import { ActionButton } from "@/components/action/ActionButton";
import { FormInput } from "@/components/FormInput";
import { SecretReferenceFieldTag } from "@/components/SecretReferenceFieldTag";
import { TickerRow } from "@/components/TickerRow";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useRecordForm } from "@/hooks/useRecordForm";
import { useTicker } from "@/hooks/useTicker";
import { modelServiceFormSchema, modelServicePatch, modelServiceValues, type ModelService, type ModelServiceFormData, type ModelServicePatch } from "@/models/ModelService";

interface ModelServiceDialogProps {
  // Prefixes the fields' ids.
  id: string;
  saved: ModelService;
  title: string;
  // What is sent to the address, and when: the Owner reads it before they confirm.
  children: ReactNode;
  modelPlaceholder: string;
  testWhy: string;
  // Runs one real request against the typed values and says how it went; it saves nothing.
  onTest: (check: string, data: Record<string, string>) => Promise<string | undefined>;
  onSave: (patch: ModelServicePatch) => Promise<unknown>;
}

// The address, model and key of a service that speaks the OpenAI format. Test must answer before Save is offered.
export const ModelServiceDialog = ({ id, saved, title, children, modelPlaceholder, testWhy, onTest, onSave }: ModelServiceDialogProps) => {
  const editing = saved.url !== "";
  const [open, setOpen] = useState(false);
  const form = useRecordForm<ModelServiceFormData>({ values: modelServiceValues(saved), resolver: zodResolver(modelServiceFormSchema) });
  const typed = useWatch({ control: form.control });
  const checks = [{ key: "answer", label: "The address answers", why: testWhy }];
  const { fresh, verified, verifying, verify, reset, outcomeFor } = useTicker(checks, typed, onTest);
  const keepsKey = saved.key_set && (typed.url ?? "").trim().replace(/\/+$/, "") === saved.url;

  const close = (next: boolean) => {
    setOpen(next);
    if (next) return;
    form.reset(modelServiceValues(saved));
    reset();
  };

  const onConfirm = async (data: ModelServiceFormData) => {
    try {
      await onSave(modelServicePatch(data));
      form.reset({ ...data, key: "" });
      setOpen(false);
      reset();
    } catch (err) {
      form.setError("root", { message: errorMessage(err) });
    }
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogTrigger asChild>
        <ActionButton permission="instance:write" verb="change this address" type="button" size="sm" variant={editing ? "outline" : "default"}>
          {editing ? "Change address" : "Set an address"}
        </ActionButton>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{children}</DialogDescription>
        </DialogHeader>
        <form onSubmit={form.handleSubmit(verified ? onConfirm : verify)} className="space-y-4">
          <FormInput control={form.control} name="url" id={`${id}_url`} label="Address" placeholder="http://localhost:11434/v1" autoComplete="off" className="text-base" />
          <FormInput control={form.control} name="model" id={`${id}_model`} label="Model" placeholder={modelPlaceholder} autoComplete="off" className="text-base" />
          <FormInput
            control={form.control}
            name="key"
            id={`${id}_key`}
            label="Key"
            type="password"
            placeholder={keepsKey ? "Leave blank to keep the current key" : "Blank if it needs none, or op://vault/item/field"}
            trailing={<SecretReferenceFieldTag control={form.control} name="key" />}
            autoComplete="new-password"
            data-1p-ignore="true"
            data-lpignore="true"
            className="text-base"
          />
          <ul className="space-y-2" aria-label="Checks">
            {checks.map((c) => (
              <TickerRow key={c.key} label={c.label} why={c.why} outcome={outcomeFor(c.key)} />
            ))}
          </ul>
          {form.formState.errors.root && <p className="text-sm text-destructive">{form.formState.errors.root.message}</p>}
          <DialogFooter>
            <Button type="submit" loading={verifying || form.formState.isSubmitting}>
              {verified && "Save"}
              {!verified && (fresh ? "Test again" : "Test")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
