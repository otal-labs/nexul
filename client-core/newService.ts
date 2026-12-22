// A service being started from a template repository (ADR 0495).
export interface NewServiceAnswers {
  // owner/name of the template repository.
  template: string;
  owner: string;
  name: string;
  public?: boolean;
  machine: string;
  // The compose file or Dockerfile to deploy; the server picks the first without it.
  path?: string;
  hostname?: string;
  service?: string;
  port?: number;
}

export type NewServiceStepKind = "repository" | "attach" | "stack" | "deploy" | "hostname";

export interface NewServiceStep {
  kind: NewServiceStepKind;
  status: "waiting" | "running" | "done" | "failed";
  // What it made: owner/name, the stack's or deploy's id, or the hostname.
  ref?: string;
  error?: string;
}

export interface NewService {
  id: string;
  project_id: string;
  answers: NewServiceAnswers;
  steps: NewServiceStep[];
  created_at: string;
  updated_at: string;
}

// A GitHub account a repository can go in. access says who has to act before the GitHub App may make one there, and
// page is where on GitHub.
export interface NewServiceAccount {
  login: string;
  type: "user" | "organization";
  avatar_url: string;
  access: "ready" | "app" | "account" | "key";
  page?: string;
}

export interface NewServicePlan {
  answers: NewServiceAnswers;
  steps: { kind: NewServiceStepKind; makes: string; blocked?: string }[];
  notes: string[];
  account: NewServiceAccount | null;
  blocked: boolean;
}
