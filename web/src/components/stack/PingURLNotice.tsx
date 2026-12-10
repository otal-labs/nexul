import { CopyButton } from "@/components/settings/CopyButton";

// A heartbeat's ping URL, shown this once: the server keeps only its hash.
export const PingURLNotice = ({ url }: { url: string }) => (
  <div className="animate-in fade-in-0 slide-in-from-top-1 mb-4 space-y-2 rounded-md border border-border bg-surface-2 p-3 duration-200 ease-out">
    <p className="text-sm font-medium">Copy the ping URL now. It won't be shown again.</p>
    <p className="text-xs text-muted-foreground">Have the job call it with GET or POST each time it finishes, such as curl -fsS -X POST and the URL.</p>
    <div className="flex items-center gap-2 rounded-md bg-card px-2 py-1.5 ring-1 ring-border">
      <code className="min-w-0 flex-1 font-mono text-xs break-all">{url}</code>
      <CopyButton value={url} label="Copy ping URL" iconOnly variant="ghost" />
    </div>
  </div>
);
