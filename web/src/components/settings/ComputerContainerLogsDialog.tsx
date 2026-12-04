import { LogsView } from "@/components/logs/LogsView";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { computerLogSource } from "@/models/ContainerLog";

interface ComputerContainerLogsDialogProps {
  computerId: string;
  container: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

// The stack page's log viewer over one container on the computer; closing the dialog stops docker logs there.
export const ComputerContainerLogsDialog = ({ computerId, container, open, onOpenChange }: ComputerContainerLogsDialogProps) => (
  <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className="gap-3 sm:max-w-[min(64rem,calc(100%-2rem))]">
      <DialogHeader>
        <DialogTitle className="font-mono break-all">{container}</DialogTitle>
        <DialogDescription>Read live from Docker on this computer. Nexul stores none of it.</DialogDescription>
      </DialogHeader>
      <LogsView key={container} source={computerLogSource(computerId, container)} />
    </DialogContent>
  </Dialog>
);
