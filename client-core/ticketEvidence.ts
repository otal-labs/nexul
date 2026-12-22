// A failed test as CI named it: plain text anyone's pull request can write, never rendered as markdown.
export interface CIFailedTest {
  name: string;
  message?: string;
  flakiness?: Flakiness;
}

// A failed test's kept results in its project's CI reports (ADR 0284): flips between pass and fail, as a share of the
// changes it could have made, and whether it passed and failed on one commit or flipped three times.
export interface Flakiness {
  runs: number;
  flips: number;
  flake_rate: number;
  flaky: boolean;
}

// What a failed test's results say beside its name: flaky with its rate, a rate once it has two runs, else nothing.
export const flakeLabel = (f?: Flakiness) => {
  if (!f || f.runs < 2) return "";
  const rate = `${f.flake_rate}% flips over ${f.runs} runs`;
  return f.flaky ? `Flaky · ${rate}` : rate;
}

// One suite's newest report on a head or linked branch; stale once the pull request's head moved past its commit.
export interface CIReport {
  id: string;
  repository: string;
  commit: string;
  branch?: string;
  suite: string;
  tests: number;
  passed: number;
  failed: number;
  skipped: number;
  pending: number;
  other: number;
  duration_ms: number;
  run_url?: string;
  failed_tests: CIFailedTest[];
  created_at: string;
  stale: boolean;
}

// The run link's host, shown beside it so a link can't pass for the CI's own; "" when it does not parse.
export const runHost = (url: string) => {
  try {
    return new URL(url).host;
  } catch {
    return "";
  }
};

// The counts worth a word, zeroes left out except passed, so a suite that skipped everything says so.
export const reportCounts = (r: CIReport) =>
  [
    `${r.passed} passed`,
    r.failed > 0 && `${r.failed} failed`,
    r.skipped > 0 && `${r.skipped} skipped`,
    r.pending > 0 && `${r.pending} pending`,
    r.other > 0 && `${r.other} other`,
  ]
    .filter(Boolean)
    .join(" · ");

// A linked pull request's CI state on its newest commit (ADR 0218).
export interface EvidenceCheck {
  owner: string;
  repo: string;
  number: number;
  state: "none" | "pending" | "passing" | "failing";
  head_sha?: string;
  failed_url?: string;
}

// One recorded test result or agent note; heads are the pull request heads it was recorded on, and a test's deploy_id
// and commit the deploy of its test target it was made against.
export interface EvidenceItem {
  id: string;
  kind: "test" | "note";
  passed: boolean;
  by_agent: boolean;
  author: string;
  summary: string;
  heads: string[];
  stale: boolean;
  message_id?: string;
  attachments: string[];
  created_at: string;
  deploy_id?: string;
  commit?: string;
  note?: string;
  classification?: FailureLabel;
}

// Why a failed test failed (ADR 0284); only a product bug sends the ticket back to its developer.
export const failureLabels = {
  product_bug: "Product bug",
  flaky: "Flaky",
  environment: "Environment",
  test_data: "Test data",
  infra: "Infra",
} as const;

export type FailureLabel = keyof typeof failureLabels;

// How many of the body's definition-of-done lines are ticked (ADR 0258); absent when the body has none.
export interface EvidenceChecklist {
  done: number;
  total: number;
}

// A ticket's proof of work (ADR 0225): proven once every check passes, the test passed and note sit on the heads, and
// every line in the body's Definition of done section is ticked. tests is every test result, newest first (ADR 0251);
// reports each suite's newest CI report, which never proves (ADR 0280).
export interface TicketEvidence {
  heads: string[];
  checks: EvidenceCheck[];
  test?: EvidenceItem;
  note?: EvidenceItem;
  checklist?: EvidenceChecklist;
  proven: boolean;
  tests: EvidenceItem[];
  reports: CIReport[];
}

// A pass recorded before the linked pull request's newest commit no longer covers the change.
export const isStalePass = (e: TicketEvidence) => !!e.test?.passed && e.test.stale && e.heads.length > 0;

export const shortSha = (sha: string) => sha.slice(0, 7);

// A deploy id's leading characters are its timestamp and repeat between deploys a minute apart; its tail tells them apart.
export const shortDeployId = (id: string) => id.slice(-8);

// preview is the branch's own deployment; shared is an environment other work also lands on.
export const TestTargetKind = {
  Preview: "preview",
  Shared: "shared",
} as const;

export type TestTargetKind = (typeof TestTargetKind)[keyof typeof TestTargetKind];

// An empty url means no deployment is safe to test on; the server never returns production. deploy_id and commit name
// the healthy deploy it runs now, absent before its first.
export interface TestTarget {
  url: string;
  kind?: TestTargetKind;
  branch?: string;
  deploy_id?: string;
  commit?: string;
  // Why a branch rule's address is not offered, when there is no url.
  reason?: string;
}

// Never a fallback to production; each surface ends it with where that rule is added.
export const noTestTargetLine = "No test environment yet. Testing never uses production, so add a branch deploy rule with its own network";

// The healthy deploy a test target runs now; an image deploy has no commit.
export const targetRunsLine = (target: Pick<TestTarget, "deploy_id" | "commit">): string => {
  if (!target.deploy_id) return "not deployed yet";
  return `runs ${target.commit ? shortSha(target.commit) : "an image deploy"}`;
};
