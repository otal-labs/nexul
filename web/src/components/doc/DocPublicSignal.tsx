import { GlobeIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { useFetchDocFolders } from "@/hooks/DocFolderHooks";
import { sitePath } from "@/models/DocFolder";
import type { Doc } from "@/models/Doc";

interface DocPublicSignalProps {
  doc: Doc;
}

// Says, where the doc is edited, that anyone can read it: its folder is published, and the mark opens the public page.
export const DocPublicSignal = ({ doc }: DocPublicSignalProps) => {
  const { data: folders } = useFetchDocFolders(doc.project_id);
  // The public site skips archived docs, so the mark would link to a missing page.
  const site = !doc.archived && folders?.find((f) => f.id === doc.folder_id)?.public;
  if (!site) return null;
  return (
    <Badge variant="outline" asChild>
      <a href={`${sitePath(site)}${doc.id}`} target="_blank" rel="noreferrer" title="Anyone with the address can read this doc" className="h-7 hover:bg-accent">
        <GlobeIcon aria-hidden />
        Public
      </a>
    </Badge>
  );
};
