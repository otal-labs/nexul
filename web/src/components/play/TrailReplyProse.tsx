import { GitPullRequest } from "lucide-react";
import { useMemo, useSyncExternalStore } from "react";

import { pullRequestLink } from "@/utils/TrailTranscriptUtility";

// The docs' markdown pipeline is the rich text editor's; it loads on the first reply so chat paints without it.
let richtext: typeof import("@/utils/RichtextUtility") | undefined;
let loading: Promise<void> | undefined;
const listeners = new Set<() => void>();
export const loadRichtext = () =>
  (loading ??= import("@/utils/RichtextUtility").then((m) => {
    richtext = m;
    for (const listener of listeners) listener();
  }));
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  void loadRichtext();
  return () => void listeners.delete(listener);
};

interface TrailReplyProseProps {
  text: string;
}

// The Agent's final reply as prose, through the same markdown pipeline docs render with, and a chip for the pull
// request it opened when the reply links one. Until the pipeline is in, the reply shows as its plain text.
export const TrailReplyProse = ({ text }: TrailReplyProseProps) => {
  const pipeline = useSyncExternalStore(subscribe, () => richtext);
  const html = useMemo(() => pipeline?.bodyToHtml(text), [pipeline, text]);
  const pr = pullRequestLink(text);
  return (
    <div className="space-y-2 px-1 py-1">
      {html === undefined ? (
        <div className="prose-rich text-sm whitespace-pre-wrap">{text}</div>
      ) : (
        <div className="prose-rich text-sm" dangerouslySetInnerHTML={{ __html: html }} />
      )}
      {pr !== null && (
        <a
          href={pr.url}
          target="_blank"
          rel="noreferrer"
          className="inline-flex items-center gap-1.5 rounded-md border border-border bg-card px-2 py-1 font-mono text-xs transition-colors duration-150 ease-standard hover:bg-accent"
        >
          <GitPullRequest className="size-3.5" aria-hidden />
          {pr.label}
        </a>
      )}
    </div>
  );
};
