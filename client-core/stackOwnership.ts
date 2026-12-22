// Who a stack's new crash and error tickets go to (internal/deploy/ownership.go): the last matching rule, then the
// repository's CODEOWNERS, then the owner. People are logins; a role is an id, whose holders take a week each. A rule
// naming a team says who a CODEOWNERS line with that team goes to.
export interface OwnerRule {
  service?: string;
  path?: string;
  team?: string;
  owner?: string;
  role?: string;
}

export interface Ownership {
  owner: string;
  owner_role?: string;
  rules: OwnerRule[];
  codeowners: boolean;
}

export interface CodeOwnersLine {
  line: number;
  pattern: string;
  owners: string[];
}

// The CODEOWNERS a stack reads; mapped names each owner's member by login or its team's role, and an owner missing from it maps to nobody.
export interface CodeOwnersFile {
  repository: string;
  branch?: string;
  found: boolean;
  problem?: string;
  lines?: CodeOwnersLine[];
  skipped?: number;
  mapped: Record<string, string>;
  unmapped: string[];
}

export interface OwnershipView extends Ownership {
  stack_id: string;
  codeowners_file?: CodeOwnersFile;
  roles?: RoleRota[];
}

// A role an ownership names: no name once it is deleted, no on_now while nobody in it can open the project.
export interface RoleRota {
  id: string;
  name: string;
  on_now: string;
}

export const roleRotaLabel = (roles: RoleRota[] | undefined, id: string) => {
  const role = roles?.find((r) => r.id === id);
  if (!role?.name) return "a role that no longer exists";
  return `${role.name} (${role.on_now ? `${role.on_now} this week` : "nobody on its rota"})`;
};

// A rule's owner is empty once their account is no longer active; the rule stays until someone removes it.
export const ruleOwnerLabel = (rule: OwnerRule, roles?: RoleRota[]) =>
  rule.owner || (rule.role ? roleRotaLabel(roles, rule.role) : "an account no longer active");

// What a rule matches: a service, a path, or a CODEOWNERS team.
export const ruleMatch = (rule: OwnerRule): { kind: "Service" | "Path" | "Team"; match: string } => {
  if (rule.service) return { kind: "Service", match: rule.service };
  if (rule.team) return { kind: "Team", match: rule.team };
  return { kind: "Path", match: rule.path ?? "" };
};

export const codeOwnersWhere = (file: CodeOwnersFile) => `${file.repository}${file.branch ? ` on ${file.branch}` : ""}`;

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

// The file's rule count and, when GitHub would skip some of its lines, how many.
export const codeOwnersCounts = (file: CodeOwnersFile) => {
  const rules = count(file.lines?.length ?? 0, "rule", "rules");
  return file.skipped ? `${rules}, ${count(file.skipped, "line", "lines")} skipped for their syntax` : rules;
};
