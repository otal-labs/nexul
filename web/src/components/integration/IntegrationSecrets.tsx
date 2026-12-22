import { CopyButton } from "@/components/settings/CopyButton";
import type { NewIntegration } from "@/models/Integration";

const SecretRow = ({ label, value, copyLabel }: { label: string; value: string; copyLabel: string }) => (
  <div className="space-y-1.5">
    <p className="text-sm">{label}</p>
    <div className="flex items-center gap-2 rounded-md bg-card px-2 py-1.5 ring-1 ring-border">
      <code className="min-w-0 flex-1 font-mono text-xs break-all">{value}</code>
      <CopyButton value={value} label={copyLabel} iconOnly variant="ghost" />
    </div>
  </div>
);

// What the service needs to know, shown this once: the server keeps only the token's hash.
export const IntegrationSecrets = ({ created }: { created: NewIntegration }) => (
  <div className="space-y-4 rounded-md border border-border bg-surface-2 p-3">
    <p className="text-sm font-medium">Copy both now. They won't be shown again.</p>
    <SecretRow label="Token, to call this instance with" value={created.token} copyLabel="Copy token" />
    <SecretRow label="Signing secret, to check X-Nexul-Signature with" value={created.webhook_secret} copyLabel="Copy signing secret" />
  </div>
);
