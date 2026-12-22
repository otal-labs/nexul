import { useState } from "react";

import { pipelineSendBackSteps, type PipelineRun } from "@nexul/client-core/pipelines";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";

interface SendBackDialogProps {
  run: PipelineRun;
  pending: boolean;
  onSend: (to: number, note: string) => void;
  onClose: () => void;
}

export const SendBackDialog = ({ run, pending, onSend, onClose }: SendBackDialogProps) => {
  const steps = pipelineSendBackSteps(run);
  const [to, setTo] = useState(String(steps[0]?.[0] ?? 0));
  const [note, setNote] = useState("");

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            onSend(Number(to), note);
          }}
        >
          <DialogHeader>
            <DialogTitle>Send back</DialogTitle>
            <DialogDescription>Every step from there runs again. The play gets your note.</DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <label htmlFor="send-back-to" className="text-sm font-medium">
              Back to
            </label>
            <Select value={to} onValueChange={setTo}>
              <SelectTrigger id="send-back-to" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {steps.map(([i, name]) => (
                  <SelectItem key={i} value={String(i)}>
                    {`${i + 1}. ${name}`}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1.5">
            <label htmlFor="send-back-note" className="text-sm font-medium">
              What has to change
            </label>
            <Textarea id="send-back-note" rows={4} maxLength={4000} value={note} onChange={(e) => setNote(e.target.value)} />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={pending || note.trim() === ""}>
              Send back
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
