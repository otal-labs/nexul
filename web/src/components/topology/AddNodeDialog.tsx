import { useState } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";

import { ExternalNodeFields } from "@/components/topology/ExternalNodeFields";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useAddTopologyNode } from "@/hooks/TopologyHooks";
import { ExternalLabel, externalNodeSchema, NodeType, type ExternalNodeFormData } from "@/models/Topology";

// crypto.randomUUID is secure-context-only (unavailable on plain http hosts), so fall back for those.
const newNodeID = () =>
  `ext-${
    typeof crypto !== "undefined" && "randomUUID" in crypto
      ? crypto.randomUUID()
      : `${Date.now()}-${Math.random().toString(16).slice(2)}`
  }`;

interface AddNodeDialogProps {
  open: boolean;
  onClose: () => void;
}

export const AddNodeDialog = ({ open, onClose }: AddNodeDialogProps) => {
  const addNode = useAddTopologyNode();
  const [error, setError] = useState<string | null>(null);
  const form = useForm<ExternalNodeFormData>({
    resolver: zodResolver(externalNodeSchema),
    defaultValues: { name: "", label: ExternalLabel.Other, url: "" },
  });

  if (!open) return null;

  const onSubmit = async () => {
    setError(null);
    const { name, label, url } = form.getValues();
    try {
      await addNode.mutateAsync({ id: newNodeID(), type: NodeType.External, position: { x: 0, y: 0 }, data: { name, label, url: url || undefined } });
      form.reset();
      onClose();
    } catch (error) {
      setError(error instanceof Error ? error.message : String(error));
    }
  };

  return (
    <Dialog open onOpenChange={(o) => { if (!o) onClose(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add external node</DialogTitle>
        </DialogHeader>
        <form id="add-external-node-form" className="space-y-4" onSubmit={form.handleSubmit(onSubmit)}>
          <ExternalNodeFields control={form.control} />
          {error && <p className="text-sm text-destructive">{error}</p>}
          <DialogFooter>
            <Button variant="outline" type="button" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={addNode.isPending}>
              Add
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
