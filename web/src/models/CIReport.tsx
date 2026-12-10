// A project's CI test reports switch (ADR 0280); token comes only in the answer that turned them on.
export interface ProjectCIReports {
  enabled: boolean;
  created_at?: string;
  token?: string;
}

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
