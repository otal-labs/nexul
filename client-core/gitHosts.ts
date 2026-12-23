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

interface RepoName {
  owner: string;
  repo: string;
}

export interface RepoLinks {
  repo: string;
  branch: (name: string) => string;
  pull: (number: number) => string;
  pullFiles: (number: number) => string;
}

// The page of a repository, its branches and pull requests, on whichever host it is. A host missing from hosts, one of
// another workspace say, is opened as its key names it: over https unless the port is 80, a ~ for each / of its path.
export const repoLinks = ({ owner, repo }: RepoName, hosts: GitHost[] = []): RepoLinks => {
  const { account, host } = splitOwner(owner);
  if (host === "") {
    const base = `https://github.com/${account}/${repo}`;
    return { repo: base, branch: (name) => `${base}/tree/${name}`, pull: (n) => `${base}/pull/${n}`, pullFiles: (n) => `${base}/pull/${n}/files` };
  }
  const scheme = /:80(~|$)/.test(host) ? "http" : "https";
  const address = hosts.find((h) => h.key === host)?.address ?? `${scheme}://${host.replaceAll("~", "/")}`;
  const base = `${address}/${account}/${repo}`;
  return { repo: base, branch: (name) => `${base}/src/branch/${name}`, pull: (n) => `${base}/pulls/${n}`, pullFiles: (n) => `${base}/pulls/${n}/files` };
};

// What to call the place a repository is on, in a sentence.
export const repoHostName = (owner: string): string => splitOwner(owner).host || "GitHub";

// The repository as T3 Code names a checkout's remote: host and path, lowercase, with no port.
export const repoRemote = (owner: string, repo: string): string => {
  const { account, host } = splitOwner(owner);
  const [name = "", ...path] = (host || "github.com").split("~");
  return [name.replace(/:\d+$/, ""), ...path, account, repo].join("/").toLowerCase();
};
