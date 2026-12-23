// Matches internal/repository's model.go JSON exactly (spec §5).

export interface Repo {
  id: number;
  owner: string;
  name: string;
  full_name: string;
  default_branch: string;
  html_url: string;
  // The connector that listed it, "github" today; a provider the web has no mark for renders no icon.
  provider: string;
  // GitHub lets new repositories be made from it.
  is_template?: boolean;
}

// Fewer characters match too much of an installation; the server refuses a shorter q.
export const REPOSITORY_SEARCH_MIN_LENGTH = 3;

// One account or organisation the GitHub App is installed on that the person's own GitHub account can see.
export interface Installation {
  id: number;
  // GitHub's id for the account, which survives a rename.
  account_id: number;
  account_login: string;
  account_type: "user" | "organization";
  account_avatar_url: string;
  repository_selection: "all" | "selected";
  // Present only for a "selected" installation.
  repository_count?: number;
  // The installation's settings page on GitHub, where its repository access is changed.
  html_url: string;
  // The person's workspaces that use it: a project there attaches one of its repositories.
  workspaces: InstallationWorkspace[];
  // Why GitHub refused to read it, a suspension for one; the other installations still list.
  problem?: string;
  // What the App asks for that the installation's owner has not accepted yet, such as "issues".
  missing_permissions?: string[];
}

export interface InstallationWorkspace {
  id: string;
  name: string;
  // The person holds projects:create there, what detaching the account takes.
  can_detach: boolean;
}

export const CandidateKinds = ["compose", "dockerfile", "railpack"] as const;
export type CandidateKind = (typeof CandidateKinds)[number];

export interface DeclaredServiceBuild {
  context: string;
  dockerfile: string;
}

export interface DeclaredService {
  name: string;
  image?: string;
  build?: DeclaredServiceBuild;
  ports: number[];
  expose: number[];
  env_keys: string[];
}

export interface Reachable {
  service: string;
  port: number;
}

export interface Candidate {
  kind: CandidateKind;
  path: string;
  name: string;
  services: DeclaredService[];
  reachable?: Reachable;
  // On a railpack candidate of a scan that named a machine to read the repository on.
  plan?: BuildPlan;
}

// How Railpack would build a repository with neither file; problem says in words why it can't as it is.
export interface BuildPlan {
  version: string;
  language?: string;
  build_command?: string;
  start_command?: string;
  port: number;
  problem?: string;
}

export interface ScanResult {
  default_branch: string;
  candidates: Candidate[];
  env_keys: string[];
}

// A manual candidate the wizard builds itself when a scan finds nothing to deploy (spec §5/§7 issue answer):
// a single Dockerfile-kind stack with no declared services yet.
export const manualCandidate = (repoName: string, dockerfilePath: string): Candidate => ({
  kind: "dockerfile",
  path: dockerfilePath,
  name: repoName,
  services: [],
});

export const preferredCandidate = (result: ScanResult): Candidate | undefined =>
  result.candidates.find((c) => c.kind === "compose") ?? result.candidates[0];

// What a scan found, as one mono line: the file, then the services it declares.
export const scanSummary = (candidate: Candidate | undefined): string => {
  if (!candidate) return "no Dockerfile or compose file";
  if (candidate.kind === "railpack") return "no Dockerfile, Railpack builds it";
  const services = candidate.services.map((s) => s.name).join(", ");
  return services ? `${candidate.path} · ${services}` : candidate.path;
};

// mapNotInstalled (server/cmd/wire_repository.go) folds "not installed" into the ErrNotFound message as free
// text ending in an install URL; this pulls it back out so the wizard can render a real link instead of prose.
export const parseInstallUrl = (message: string): string | undefined => message.match(/https:\/\/\S+/)?.[0];
