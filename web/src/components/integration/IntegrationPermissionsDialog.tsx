import { useState } from "react";

import { PermissionLevels } from "@/components/access/PermissionLevels";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchScopeCatalog } from "@/hooks/AutomationHooks";
import { useSetIntegrationScopes } from "@/hooks/IntegrationHooks";
import type { Integration } from "@/models/Integration";
import { SCOPES_AS_BEFORE } from "@/models/Permission";

interface IntegrationPermissionsDialogProps {
  integration: Integration;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

const PermissionsForm = ({ integration, onClose }: { integration: Integration; onClose: () => void }) => {
  const { data: catalog, isPending, error } = useFetchScopeCatalog();
  const [scopes, setScopes] = useState(() => integration.scopes.filter((scope) => scope !== SCOPES_AS_BEFORE));
  const save = useSetIntegrationScopes(integration.id);
  return (
    <>
      <DialogBody className="scroll-edge space-y-4">
        {integration.scopes.includes(SCOPES_AS_BEFORE) && (
          <p className="text-sm">Added before an update, so these still allow what they did then. Save to hold it to exactly what you pick here.</p>
        )}
        {isPending && <LoadingDisplay />}
        {error && <ErrorDisplay error={error} />}
        {catalog && (
          <div className="@container">
            <PermissionLevels entries={catalog} value={scopes} onChange={setScopes} />
          </div>
        )}
      </DialogBody>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          Cancel
        </Button>
        <Button type="button" disabled={scopes.length === 0} loading={save.isPending} onClick={() => save.mutate(scopes, { onSuccess: onClose })}>
          Save
        </Button>
      </DialogFooter>
    </>
  );
};

export const IntegrationPermissionsDialog = ({ integration, open, onOpenChange }: IntegrationPermissionsDialogProps) => (
  <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className="sm:max-w-xl">
      <DialogHeader>
        <DialogTitle>Permissions of {integration.name}</DialogTitle>
        <DialogDescription>What its token may do, and which kinds of events it hears, from the next one on.</DialogDescription>
      </DialogHeader>
      {open && <PermissionsForm integration={integration} onClose={() => onOpenChange(false)} />}
    </DialogContent>
  </Dialog>
);
