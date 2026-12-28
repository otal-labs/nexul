import { formatBytes } from "@nexul/client-core/fileSize";

import { ComputerFact } from "@/components/settings/ComputerFact";
import { ComputerGitIdentityFact } from "@/components/settings/ComputerGitIdentityFact";
import { ComputerToolFacts } from "@/components/settings/ComputerToolFacts";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useFetchHarnessProviders } from "@/hooks/PairingHooks";
import { cn } from "@/lib/utils";
import { GITHUB_SIGN_IN, SIGN_IN, type ComputerFacts, type MissingProviderFacts, type ProviderFacts, type UsageWindow } from "@/models/ComputerFacts";
import type { Computer } from "@/models/Pairing";
import { inSentence } from "@/models/Schedule";
import { formatAheadTime, formatRelativeTime } from "@/utils/TimeUtility";

// Past this many, a computer's T3 Code projects end in a count, so the fold stays a glance.
const SHOWN_PROJECTS = 5;

interface UsageWindowLineProps {
  usage: UsageWindow;
}

const UsageWindowLine = ({ usage }: UsageWindowLineProps) => {
  const used = Math.floor(usage.used_percent);
  return (
    <li className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1">
      <span className="truncate text-muted-foreground" title={usage.label}>
        {usage.label}
      </span>
      <span className="font-mono text-muted-foreground tabular-nums">
        {used}% used{usage.resets_at && ` · resets ${inSentence(formatAheadTime(usage.resets_at))}`}
      </span>
      <span role="meter" aria-label={`${usage.label} usage`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={used} className="col-span-2 h-1 overflow-hidden rounded-full bg-muted">
        <span className={cn("block h-full", used >= 100 ? "bg-warning" : "bg-foreground/60")} style={{ width: `${used}%` }} />
      </span>
    </li>
  );
};

interface ProviderFactLineProps {
  provider: ProviderFacts;
  // What the computer answers now; undefined until it does, or while it is offline.
  live: UsageWindow[] | undefined;
}

const ProviderFactLine = ({ provider, live }: ProviderFactLineProps) => {
  const usage = live ?? provider.usage ?? [];
  const signIn = SIGN_IN[provider.sign_in];
  const models = `${provider.models.length} ${provider.models.length === 1 ? "model" : "models"}`;
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
      <span className="break-words text-foreground">{provider.name}</span>
      <SettingsStatus tone={signIn.tone} detail={<span className="font-mono tabular-nums">{[provider.version, models].filter(Boolean).join(" · ")}</span>}>
        {signIn.text}
      </SettingsStatus>
      {usage.length > 0 && (
        <ul aria-label={`${provider.name} usage`} className="w-full space-y-2 py-1.5">
          {usage.map((window) => (
            <UsageWindowLine key={window.id} usage={window} />
          ))}
        </ul>
      )}
    </li>
  );
};

interface MissingProviderFactLineProps {
  provider: MissingProviderFacts;
}

const MissingProviderFactLine = ({ provider }: MissingProviderFactLineProps) => (
  <li className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
    <span className="break-words text-foreground">{provider.name}</span>
    <SettingsStatus tone="warning">Not installed</SettingsStatus>
  </li>
);

interface ProjectFactLineProps {
  project: ComputerFacts["projects"][number];
}

const ProjectFactLine = ({ project }: ProjectFactLineProps) => (
  <li className="flex min-w-0 flex-wrap gap-x-2">
    <span className="text-foreground">{project.title}</span>
    <span className="min-w-0 font-mono break-all text-muted-foreground">{project.path}</span>
  </li>
);

interface ComputerFactRowsProps {
  computer: Computer;
  facts: ComputerFacts;
  factsAt: string | undefined;
}

// What the computer's runner and its T3 Code report; only the computer's owner ever receives them.
export const ComputerFactRows = ({ computer, facts, factsAt }: ComputerFactRowsProps) => {
  const system = [facts.os, facts.arch].filter(Boolean).join(" · ");
  const github = facts.github_sign_in && GITHUB_SIGN_IN[facts.github_sign_in];
  const hidden = facts.projects.length - SHOWN_PROJECTS;
  const missing = facts.missing_providers ?? [];
  const { data: live } = useFetchHarnessProviders(computer.runner?.connected ? computer.id : "");
  return (
    <>
      {(facts.providers.length > 0 || missing.length > 0) && (
        <ComputerFact label="Provider CLIs">
          <ul className="space-y-1">
            {facts.providers.map((provider) => (
              <ProviderFactLine key={provider.id} provider={provider} live={live?.find((p) => p.id === provider.id)?.usage} />
            ))}
            {missing.map((provider) => (
              <MissingProviderFactLine key={provider.id} provider={provider} />
            ))}
          </ul>
        </ComputerFact>
      )}
      {facts.tools && facts.tools.length > 0 && <ComputerToolFacts computerId={computer.id} tools={facts.tools} />}
      {facts.projects.length > 0 && (
        <ComputerFact label="T3 projects">
          <ul className="space-y-1">
            {facts.projects.slice(0, SHOWN_PROJECTS).map((project) => (
              <ProjectFactLine key={project.id} project={project} />
            ))}
            {hidden > 0 && <li className="text-muted-foreground">and {hidden} more</li>}
          </ul>
        </ComputerFact>
      )}
      {(facts.hostname || system) && (
        <ComputerFact label="Computer">
          <span className="font-mono break-all">{facts.hostname}</span>
          {system && <span className="ml-2 font-mono text-muted-foreground">{system}</span>}
        </ComputerFact>
      )}
      <ComputerGitIdentityFact computer={computer} facts={facts} />
      {github && (
        <ComputerFact label="GitHub">
          <SettingsStatus tone={github.tone} detail={github.detail}>
            {github.text}
          </SettingsStatus>
        </ComputerFact>
      )}
      {facts.free_disk_bytes !== undefined && (
        <ComputerFact label="Free disk">
          <span className="font-mono tabular-nums">{formatBytes(facts.free_disk_bytes)}</span>
        </ComputerFact>
      )}
      {facts.runner_version && (
        <ComputerFact label="Nexul app">
          <span className="font-mono">{facts.runner_version}</span>
        </ComputerFact>
      )}
      {facts.cloudflared && (
        <ComputerFact label="cloudflared">
          <span className="font-mono">{facts.cloudflared}</span>
        </ComputerFact>
      )}
      {factsAt && (
        <ComputerFact label="Facts changed">
          <span className="font-mono tabular-nums">{formatRelativeTime(factsAt)}</span>
        </ComputerFact>
      )}
    </>
  );
};
