import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { useSaveCase } from "@/hooks/PlayCaseHooks";
import { SaveCaseFormSchema, type SaveCaseFormData } from "@/models/PlayCase";

interface SaveCaseDialogProps {
  trailId: string;
  onClose: () => void;
}

// What turns a run into a case: the command that says whether a run did the work, and the commit runs start from.
export const SaveCaseDialog = ({ trailId, onClose }: SaveCaseDialogProps) => {
  const save = useSaveCase(trailId);
  const { register, handleSubmit, formState } = useForm<SaveCaseFormData>({ resolver: zodResolver(SaveCaseFormSchema), defaultValues: { check: "", base_commit: "" } });
  const submit = handleSubmit((data) =>
    save.mutate(data, {
      onSuccess: () => {
        toast.success("Saved. Run it from the play's Cases");
        onClose();
      },
    }),
  );

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form className="grid gap-4" onSubmit={(e) => void submit(e)}>
          <DialogHeader>
            <DialogTitle>Save as a case</DialogTitle>
            <DialogDescription>Keeps a copy of the ticket as it is now, to try the play's instructions on again.</DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <label htmlFor="case-check" className="text-sm font-medium">
              Test command
            </label>
            <Textarea id="case-check" rows={2} className="technical" placeholder="npm ci && npm test" aria-invalid={!!formState.errors.check || undefined} {...register("check")} />
            <p className="text-xs text-muted-foreground">Runs in each run's fresh checkout, so include any install step. Exit code 0 passes.</p>
            {formState.errors.check && <p className="text-xs text-destructive">{formState.errors.check.message}</p>}
          </div>
          <div className="grid gap-1.5">
            <label htmlFor="case-commit" className="text-sm font-medium">
              Start commit
            </label>
            <Input id="case-commit" className="technical" placeholder="The checkout's branch" aria-invalid={!!formState.errors.base_commit || undefined} {...register("base_commit")} />
            <p className="text-xs text-muted-foreground">Pick one from before the work was done, or runs may find it finished.</p>
            {formState.errors.base_commit && <p className="text-xs text-destructive">{formState.errors.base_commit.message}</p>}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={save.isPending}>
              Save
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
