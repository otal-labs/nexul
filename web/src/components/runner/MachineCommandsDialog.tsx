import { MachineCommands } from "@/components/runner/MachineCommands";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import type { Machine } from "@/models/Runner";

interface MachineCommandsDialogProps {
  machine: Machine;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

// A machine's commands: its switch, a command to run on one of its runners, and what ran there.
export const MachineCommandsDialog = ({ machine, open, onOpenChange }: MachineCommandsDialogProps) => (
  <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className="sm:max-w-xl">
      <DialogHeader>
        <DialogTitle>Commands on {machine.name}</DialogTitle>
        <DialogDescription>Each runs on the runner you pick, as the user it runs as: root on Linux.</DialogDescription>
      </DialogHeader>
      <DialogBody>{open && <MachineCommands machine={machine} />}</DialogBody>
    </DialogContent>
  </Dialog>
);
