import { gitHostKindLabel, type GitHost } from "@nexul/client-core/gitHosts";

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

// Radix bans an empty value, which is GitHub's.
const GITHUB = "github";

interface RepositorySourceSelectProps {
  hosts: GitHost[];
  // A connected host's key, "" for GitHub.
  value: string;
  onChange: (key: string) => void;
}

// Where to look for a repository; shown only when the workspace connected a git host beside GitHub.
export const RepositorySourceSelect = ({ hosts, value, onChange }: RepositorySourceSelectProps) => (
  <Select value={value || GITHUB} onValueChange={(next) => onChange(next === GITHUB ? "" : next)}>
    <SelectTrigger aria-label="Git host">
      <SelectValue />
    </SelectTrigger>
    <SelectContent>
      <SelectItem value={GITHUB}>GitHub</SelectItem>
      {hosts.map((host) => (
        <SelectItem key={host.id} value={host.key}>
          {host.key} · {gitHostKindLabel[host.kind]}
        </SelectItem>
      ))}
    </SelectContent>
  </Select>
);
