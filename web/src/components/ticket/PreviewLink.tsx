import { ExternalLink } from "lucide-react";

import { TestTargetKind, targetRunsLine } from "@nexul/client-core/ticketEvidence";

import { useFetchTestTarget } from "@/hooks/TicketTestHooks";

interface PreviewLinkProps {
  ticketId: string;
}

// The linked branch's own copy, once a deploy of it is healthy and its hostname leads to it, else why it can't be opened.
export const PreviewLink = ({ ticketId }: PreviewLinkProps) => {
  const { data: target } = useFetchTestTarget(ticketId);
  if (target?.kind !== TestTargetKind.Preview) return null;
  if (target.reason) return <p className="px-2 text-xs text-pretty wrap-anywhere text-muted-foreground">No preview: {target.reason}</p>;
  if (!target.deploy_id) return null;
  return (
    <a
      href={target.url}
      target="_blank"
      rel="noreferrer"
      title={`${target.url} ${targetRunsLine(target)}`}
      className="flex min-w-0 items-center gap-2 px-2 py-1 text-xs hover:underline"
    >
      <ExternalLink className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
      Preview
      <span className="min-w-0 truncate font-mono text-muted-foreground">{target.url.replace("https://", "")}</span>
    </a>
  );
};
