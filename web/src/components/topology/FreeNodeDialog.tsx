import { zodResolver } from "@hookform/resolvers/zod";

import { ActionButton } from "@/components/action/ActionButton";
import { FormInput } from "@/components/FormInput";
import { ExternalNodeFields } from "@/components/topology/ExternalNodeFields";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useRemoveTopologyNode, useSaveTopology } from "@/hooks/TopologyHooks";
import { useRecordForm } from "@/hooks/useRecordForm";
import {
  ExternalLabel,
  externalNodeSchema,
  NodeType,
  type ExternalNode,
  type ExternalNodeFormData,
  type NetworkNode,
  type TopologyNode,
} from "@/models/Topology";
import { useFlowStore } from "@/stores/flowStore";

interface FreeNodeDialogProps {
  node: NetworkNode | ExternalNode | null;
  onClose: () => void;
}

const externalFormDefaults = (node: NetworkNode | ExternalNode | null): ExternalNodeFormData => {
  if (!node) return { name: "", label: ExternalLabel.Other, url: "" };
  if (node.type === NodeType.External) return { name: node.data.name, label: node.data.label, url: node.data.url ?? "" };
  return { name: node.data.name, label: ExternalLabel.Other, url: "" };
};

// Network and external nodes are freely edited/deleted here; service nodes belong to their definition.
export const FreeNodeDialog = ({ node, onClose }: FreeNodeDialogProps) => {
  const save = useSaveTopology();
  const removeNode = useRemoveTopologyNode();
  const isNetwork = node?.type === NodeType.Network;
  const form = useRecordForm<ExternalNodeFormData>({
    resolver: zodResolver(externalNodeSchema),
    values: externalFormDefaults(node),
  });

  if (!node) return null;

  const onSave = async (data: ExternalNodeFormData) => {
    try {
      const setNodes = useFlowStore.getState().setNodes;
      const current = useFlowStore.getState().nodes;
      const updated = current.map((n: TopologyNode): TopologyNode => {
        if (n.id !== node.id) return n;
        if (n.type === NodeType.Network) {
          return { ...n, data: { name: data.name } } as NetworkNode;
        }
        if (n.type === NodeType.External) {
          return { ...n, data: { name: data.name, label: data.label, url: data.url || undefined } } as ExternalNode;
        }
        return n;
      });
      setNodes(updated);
      await save.mutateAsync();
      onClose();
    } catch {
      // Error is surfaced by the hook's toast.
    }
  };

  const onDelete = async () => {
    try {
      await removeNode.mutateAsync(node.id);
      onClose();
    } catch {
      // Error is surfaced by the hook's toast.
    }
  };

  const title = `Edit ${node.data.name}`;

  return (
    <Dialog open onOpenChange={(o) => { if (!o) onClose(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <form id="edit-free-node-form" className="space-y-4" onSubmit={form.handleSubmit(onSave)}>
          {isNetwork && <FormInput control={form.control} name="name" label="Network name" placeholder="app-net" />}
          {!isNetwork && <ExternalNodeFields control={form.control} />}
          <DialogFooter>
            <Button variant="outline" type="button" onClick={onClose}>
              Cancel
            </Button>
            <ActionButton permission="topology:delete" verb="delete topology nodes" variant="destructive" type="button" onClick={onDelete} loading={removeNode.isPending}>
              Delete
            </ActionButton>
            <ActionButton permission="topology:write" verb="edit topology nodes" type="submit" loading={save.isPending}>
              Save
            </ActionButton>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
