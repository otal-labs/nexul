// Who a stack's new crash and error tickets go to (internal/deploy/ownership.go): the last matching rule, then the
// repository's CODEOWNERS, then the owner. People are logins.
export interface OwnerRule {
  service?: string;
  path?: string;
  owner: string;
}

export interface Ownership {
  owner: string;
  rules: OwnerRule[];
  codeowners: boolean;
}

export interface CodeOwnersLine {
  line: number;
  pattern: string;
  owners: string[];
}

// The CODEOWNERS a stack reads; mapped names each owner's member by login, and an owner missing from it maps to nobody.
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
}

// A rule's owner is empty once their account is no longer active; the rule stays until someone removes it.
export const ruleOwnerLabel = (rule: OwnerRule) => rule.owner || "an account no longer active";

export const codeOwnersWhere = (file: CodeOwnersFile) => `${file.repository}${file.branch ? ` on ${file.branch}` : ""}`;

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

// The file's rule count and, when GitHub would skip some of its lines, how many.
export const codeOwnersCounts = (file: CodeOwnersFile) => {
  const rules = count(file.lines?.length ?? 0, "rule", "rules");
  return file.skipped ? `${rules}, ${count(file.skipped, "line", "lines")} skipped for their syntax` : rules;
};
