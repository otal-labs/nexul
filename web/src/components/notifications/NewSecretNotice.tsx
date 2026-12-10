import { CopyButton } from "@/components/settings/CopyButton";

// A signing secret the server just made, shown this once; the receiver checks X-Nexul-Signature with it.
export const NewSecretNotice = ({ secret }: { secret: string }) => (
  <div className="animate-in fade-in-0 slide-in-from-top-1 mb-4 space-y-2 rounded-md border border-border bg-surface-2 p-3 duration-200 ease-out">
    <p className="text-sm font-medium">Copy the signing secret now. It won't be shown again.</p>
    <p className="text-xs text-muted-foreground">Each post carries X-Nexul-Signature, sha256= and the HMAC of its body under this secret.</p>
    <div className="flex items-center gap-2 rounded-md bg-card px-2 py-1.5 ring-1 ring-border">
      <code className="min-w-0 flex-1 font-mono text-xs break-all">{secret}</code>
      <CopyButton value={secret} label="Copy signing secret" iconOnly variant="ghost" />
    </div>
  </div>
);
