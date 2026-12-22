import { Link2Icon } from "lucide-react";
import { useState } from "react";

import { SHARE_LINK_DAYS } from "@nexul/client-core/docSharing";

import { ActionButton } from "@/components/action/ActionButton";
import { CopyButton } from "@/components/settings/CopyButton";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useCreateDocShareLink } from "@/hooks/DocShareLinkHooks";
import type { Doc } from "@/models/Doc";
import { shareLinkAddress } from "@/models/DocShareLink";

interface DocShareLinkCreateProps {
  doc: Doc;
}

const daysLabel = (days: number) => (days === 1 ? "1 day" : `${days} days`);

// Makes a link that lasts the picked days; its address shows here once, as only its hash is kept.
export const DocShareLinkCreate = ({ doc }: DocShareLinkCreateProps) => {
  const create = useCreateDocShareLink(doc.id);
  const [days, setDays] = useState("30");
  const address = create.data?.url && shareLinkAddress(create.data.url);
  return (
    <div className="space-y-3">
      <div className="flex items-center gap-2">
        <span id="share-link-days" className="text-sm text-muted-foreground">
          Expires after
        </span>
        <Select value={days} onValueChange={setDays}>
          <SelectTrigger aria-labelledby="share-link-days" className="w-28">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {SHARE_LINK_DAYS.map((d) => (
              <SelectItem key={d} value={String(d)}>
                {daysLabel(d)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <ActionButton permission="docs:publish" projectId={doc.project_id} verb="share docs publicly" icon={Link2Icon} type="button" size="sm" className="ml-auto" disabled={doc.archived} loading={create.isPending} onClick={() => create.mutate(Number(days))}>
          Create link
        </ActionButton>
      </div>
      {address && (
        <div className="animate-in fade-in-0 slide-in-from-top-1 space-y-2 rounded-md bg-muted p-4 duration-200 ease-out">
          <p className="text-sm font-medium">Copy this link now. It won&apos;t be shown again.</p>
          <div className="flex items-center gap-2">
            <p className="min-w-0 flex-1 truncate rounded-md bg-card p-2 font-mono text-xs">{address}</p>
            <CopyButton value={address} label="Copy" />
          </div>
        </div>
      )}
    </div>
  );
};
