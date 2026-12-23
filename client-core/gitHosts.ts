// The Gitea and Forgejo hosts a workspace connected (ADR 0525). A repository's owner names its host after an @, as in
// acme@git.example.com; one without it is on GitHub.
export interface GitHost {
  id: string;
  key: string;
  kind: GitHostKind;
  address: string;
  // Present only for whoever may change the connection.
  access?: GitHostAccess;
}

export const GIT_HOST_KINDS = ["gitea", "forgejo"] as const;
export type GitHostKind = (typeof GIT_HOST_KINDS)[number];

export interface GitHostAccess {
  account: string;
  version: string;
  repositories: number;
  has_clone_token: boolean;
  has_ca_cert: boolean;
  connected_at: string;
}

export const gitHostKindLabel: Record<GitHostKind, string> = { gitea: "Gitea", forgejo: "Forgejo" };

export const splitOwner = (owner: string): { account: string; host: string } => {
  const at = owner.indexOf("@");
  if (at < 0) return { account: owner, host: "" };
  return { account: owner.slice(0, at), host: owner.slice(at + 1) };
};

export const joinOwner = (account: string, host: string): string => (host === "" ? account : `${account}@${host}`);
