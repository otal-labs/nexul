import { useState } from "react";

import { PermissionLevels } from "@/components/access/PermissionLevels";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchScopeCatalog } from "@/hooks/AutomationHooks";
import { useSetIntegrationScopes } from "@/hooks/IntegrationHooks";
import type { Integration } from "@/models/Integration";

interface IntegrationPermissionsDialogProps {
  integration: Integration;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

const PermissionsForm = ({ integration, onClose }: { integration: Integration; onClose: () => void }) => {
  const { data: catalog, isPending, error } = useFetchScopeCatalog();
  const [scopes, setScopes] = useState(integration.scopes);
  const save = useSetIntegrationScopes(integration.id);
  return (
    <>
      <DialogBody className="scroll-edge">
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
