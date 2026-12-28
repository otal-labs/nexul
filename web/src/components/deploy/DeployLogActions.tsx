import { CopyIcon, DownloadIcon } from "lucide-react";
import { toast } from "sonner";

import type { DeployLogLine } from "@nexul/client-core/deployLog";

import { Button } from "@/components/ui/button";
import { copyText } from "@/lib/clipboard";
import { logToText } from "@/utils/DeployLogUtility";

interface DeployLogActionsProps {
  deployId: string;
  lines: DeployLogLine[];
}

export const DeployLogActions = ({ deployId, lines }: DeployLogActionsProps) => {
  const empty = lines.length === 0;

  const download = () => {
    const url = URL.createObjectURL(new Blob([logToText(lines)], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `deploy-${deployId}.log`;
    a.click();
    // Revoked on the next tick: revoking inside the click handler can cancel the download in some browsers.
    setTimeout(() => URL.revokeObjectURL(url), 0);
  };

  const copy = async () => {
    if (await copyText(logToText(lines))) toast.success("Log copied");
  };

  return (
    <div className="flex items-center gap-0.5">
      <Button type="button" variant="ghost" size="sm" className="h-7 text-xs text-muted-foreground hover:text-foreground" aria-label="Download log" onClick={download} disabled={empty}>
        <DownloadIcon aria-hidden /> Download
      </Button>
      <Button type="button" variant="ghost" size="sm" className="h-7 text-xs text-muted-foreground hover:text-foreground" aria-label="Copy log" onClick={() => void copy()} disabled={empty}>
        <CopyIcon aria-hidden /> Copy
      </Button>
    </div>
  );
};
