import { useState } from "react";

import { secretScanOf } from "@nexul/client-core/secretFindings";

import { SecretFindingsList } from "@/components/project/SecretFindingsList";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Switch } from "@/components/ui/switch";
import { useFetchSecretScans } from "@/hooks/SecretScanHooks";
import type { RepoRef } from "@/models/Project";

interface SecretFindingsDialogProps {
  projectId: string;
  repo: RepoRef;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

// A repository's secret findings: what each push to its default branch added, newest first, with the way to set one aside.
export const SecretFindingsDialog = ({ projectId, repo, open, onOpenChange }: SecretFindingsDialogProps) => {
  const [dismissed, setDismissed] = useState(false);
  const { data: scans } = useFetchSecretScans(projectId);
  const scan = secretScanOf(scans, repo.owner, repo.name);
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Secret findings in {repo.full_name}</DialogTitle>
          <DialogDescription>
            Each is a value a push added to git history. Removing the line keeps it in history: revoke it, then dismiss the finding.
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-muted-foreground">
              {!scan?.enabled && "The scan is off; only an Owner turns it on."}
              {scan?.enabled && !!scan.skipped && `${scan.skipped} not read. Last: ${scan.skip_reason}.`}
            </p>
            <label className="flex items-center gap-2 text-xs text-muted-foreground">
              Show dismissed
              <Switch size="sm" checked={dismissed} onCheckedChange={setDismissed} aria-label="Show dismissed findings" />
            </label>
          </div>
          {open && <SecretFindingsList projectId={projectId} repo={repo} dismissed={dismissed} />}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
};
