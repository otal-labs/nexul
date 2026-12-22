import { microheaderClass } from "@/components/Microheader";
import { useBootstrapStatus } from "@/hooks/AuthHooks";

// GitHub's form names its permissions in words, the manifest by key.
const WORDS: Record<string, { name: string; why: string }> = {
  checks: { name: "Checks", why: "to show a pull request's checks" },
  contents: { name: "Contents", why: "to clone and build" },
  issues: { name: "Issues", why: "to sync them with tickets" },
  pull_requests: { name: "Pull requests", why: "to link them to tickets" },
  repository_hooks: { name: "Webhooks", why: "to hear about pushes" },
};

// What to tick on GitHub's form, one row per repository permission; Metadata is always included.
export const GitHubAppPermissions = () => {
  const { data: status } = useBootstrapStatus();
  return (
    <div>
      <p className={microheaderClass}>Repository permissions</p>
      <ul className="mt-1.5 divide-y divide-border border-y border-border" aria-label="Repository permissions">
        {Object.entries(status?.github_permissions ?? {}).map(([key, access]) => (
          <li key={key} className="flex items-baseline justify-between gap-4 py-2 text-row">
            <span>{WORDS[key]?.name ?? key}{WORDS[key] && <span className="text-muted-foreground"> · {WORDS[key].why}</span>}</span>
            <span className="font-mono text-xs text-muted-foreground">{access === "write" ? "read and write" : "read"}</span>
          </li>
        ))}
      </ul>
    </div>
  );
};
