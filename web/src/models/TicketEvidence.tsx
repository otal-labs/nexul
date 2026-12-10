import type { CIReport } from "@/models/CIReport";
import type { CheckState } from "@/models/CodeReview";

// A linked pull request's CI state on its newest commit (ADR 0218).
export interface EvidenceCheck {
  owner: string;
  repo: string;
  number: number;
  state: CheckState;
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
