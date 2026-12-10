import { Sparkles } from "lucide-react";
import { useState } from "react";

import { PlayRunDialog } from "@/components/play/PlayRunDialog";
import { Button } from "@/components/ui/button";
import { useRunBlockedReason } from "@/hooks/PairingProjectHooks";
import type { ListedPlay } from "@/models/Play";
import type { Deploy } from "@/models/Stack";

interface DeployRowDiagnoseProps {
  play: ListedPlay;
  projectId: string;
  deploy: Deploy;
}

// A failed row's own Diagnose, beside its link rather than inside it, opening the usual run dialog on that deploy.
export const DeployRowDiagnose = ({ play, projectId, deploy }: DeployRowDiagnoseProps) => {
  const blocked = useRunBlockedReason(projectId, play.repository === "tests");
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="h-7 px-2 text-xs"
        disabled={blocked !== ""}
        title={blocked || play.description}
        onClick={() => setOpen(true)}
      >
        <Sparkles className="size-3.5" aria-hidden />
        Diagnose
      </Button>
      <PlayRunDialog play={play} projectId={projectId} targetType="stack" targetId={deploy.stack_id} deployId={deploy.id} open={open} onClose={() => setOpen(false)} />
    </>
  );
};
