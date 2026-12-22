// @vitest-environment node
import * as fc from "fast-check";
import { describe, expect, it } from "vitest";

import { answersChangedSinceWritten, askedRounds, clarificationPhase, roundNumber, type Clarification } from "@nexul/client-core/clarification";
import { NotificationKind, SubjectType } from "@nexul/client-core/notifications";

import { t3Status, type T3Facts } from "@/models/ComputerFacts";
import { setupSummary, type ComputerSetup } from "@/models/Pairing";
import type { Notification } from "@/models/Notification";
import { groupInbox, playRunOutcome } from "@/utils/InboxUtility";

const at = (minute: number) => new Date(Date.UTC(2026, 0, 1, 0, minute)).toISOString();

// One provider on a computer: whether it is switched on, was confirmed, how its newest setup turn stands, and its skills.
const provider = fc.record({
  on: fc.boolean(),
  confirmed: fc.boolean(),
  turn: fc.constantFrom("none" as const, "running" as const, "failed" as const, "confirmed" as const),
  outdated: fc.boolean(),
});

const setupOf = (providers: { on: boolean; confirmed: boolean; turn: string; outdated: boolean }[], confirmed: boolean) =>
  ({
    computer_id: "c-1",
    confirmed_at: confirmed ? at(1) : null,
    providers: providers.map((p, i) => ({ provider: `p${i}`, confirmed_at: p.confirmed ? at(1) : null, skills_outdated: p.outdated })),
    turns: providers.flatMap((p, i) => (p.turn === "none" ? [] : [{ provider: `p${i}`, provider_name: `Provider ${i}`, state: p.turn, kind: "setup" }])),
    skipped_providers: providers.flatMap((p, i) => (p.on ? [] : [`p${i}`])),
    models: {},
    model_options: {},
    folder: "",
  }) as unknown as ComputerSetup;

describe("a computer's setup status", () => {
  it("says failed, running or confirmed only for a provider that is, and never for one switched off", async () => {
    await fc.assert(
      fc.property(fc.array(provider, { maxLength: 4 }), fc.boolean(), (providers, confirmed) => {
        const summary = setupSummary(setupOf(providers, confirmed));
        const running = providers.some((p) => p.turn === "running");
        const failed = providers.flatMap((p, i) => (p.on && p.turn === "failed" && !p.confirmed ? [`p${i}`] : []));

        expect(summary.state === "running").toBe(running);
        expect(summary.state === "failed").toBe(!running && failed.length > 0);
        if (summary.state === "failed") expect(summary.providers?.map((p) => p.provider)).toEqual(failed);
        if (summary.state === "confirmed") expect(confirmed).toBe(true);
        // An empty list would leave the status ending in a separator with nothing after it.
        expect(summary.providers).not.toEqual([]);
      }),
    );
  });
});

describe("T3 Code's status on a computer", () => {
  it("reads as running only while the computer is online and T3 Code answers", async () => {
    const facts = fc.record({ state: fc.constantFrom("answering", "installing", "not_running", "missing", "not_loopback"), install: fc.constantFrom(undefined, "desktop_app", "cli") });
    await fc.assert(
      fc.property(facts, fc.boolean(), (t3, offline) => {
        expect(t3Status(t3 as unknown as T3Facts, offline).tone === "success").toBe(!offline && t3.state === "answering");
      }),
    );
  });
});

// What the server words into a run's notice (internal/workspace, playNotice): "<play> <outcome> on <the target's title>".
const outcomes = ["finished", "failed", "interrupted", "stalled", "resumed"] as const;
const words = fc.array(fc.constantFrom("Login", "failed", "finished", "stalled", "interrupted", "resumed", "on", "Safari", "again"), { minLength: 1, maxLength: 6 }).map((w) => w.join(" "));
const run = fc.record({ asked: fc.boolean(), outcome: fc.constantFrom(...outcomes) });

const runNotice = (id: number, outcome: string, target: string): Notification => ({
  id: `n${id}`,
  user_id: "u-1",
  workspace_id: "w-1",
  kind: outcome === "needs your answer" ? NotificationKind.PlayRunWaiting : NotificationKind.PlayRunFinished,
  subject_type: SubjectType.Ticket,
  subject_id: "t-1",
  subject_title: `Fix with AI ${outcome} on ${target}`,
  read: false,
  created_at: at(id),
});

describe("a play run in the inbox", () => {
  it("shows how the run ended, whatever words the ticket's own title holds", async () => {
    await fc.assert(
      fc.property(fc.constantFrom(...outcomes), words, (outcome, title) => {
        expect(playRunOutcome(runNotice(0, outcome, title))).toBe(outcome);
      }),
    );
  });

  it("needs an answer exactly while the newest question's run has not gone on", async () => {
    await fc.assert(
      fc.property(fc.array(run, { minLength: 1, maxLength: 5 }), fc.boolean(), words, (runs, open, title) => {
        const told = runs.flatMap((r) => [...(r.asked ? ["needs your answer"] : []), r.outcome]);
        if (open) told.push("needs your answer");
        const [entry] = groupInbox(told.map((outcome, i) => runNotice(i, outcome, title)));
        const lastAsked = runs.filter((r) => r.asked).at(-1);
        const went = lastAsked && runs.slice(runs.indexOf(lastAsked)).at(-1)?.outcome;
        const want = open ? "waiting" : went === "finished" ? "answered" : undefined;

        expect(entry && "answer" in entry ? entry.answer : undefined).toBe(want);
      }),
    );
  });
});

// Rounds in order: how many questions each asked, when it wrote the doc if it found no gaps, and when its answers were saved.
const round = fc.record({ answers: fc.array(fc.option(fc.integer({ min: 0, max: 60 }), { nil: undefined }), { maxLength: 3 }), wroteAt: fc.integer({ min: 0, max: 60 }) });

const clarificationOf = (rounds: { answers: (number | undefined)[]; wroteAt: number }[]) =>
  ({
    running: false,
    closed: false,
    can_answer: true,
    can_close: true,
    rounds: rounds.map((r, i) => ({
      round: i + 1,
      // A round that asked nothing found no gaps, and wrote the answers into the doc.
      ...(r.answers.length === 0 && { no_gaps_at: at(r.wroteAt) }),
      questions: r.answers.map((minute, q) => ({ id: `q${i}-${q}`, round: i + 1, selected: [], text: minute === undefined ? "" : "Yes", skipped: false, ...(minute !== undefined && { answered_at: at(minute) }) })),
    })),
  }) as unknown as Clarification;

describe("a doc's questions", () => {
  it("numbers the rounds that asked something without a hole, and is answered only when nothing waits", async () => {
    await fc.assert(
      fc.property(fc.array(round, { maxLength: 6 }), (rounds) => {
        const c = clarificationOf(rounds);
        expect(askedRounds(c).map((r) => roundNumber(c, r))).toEqual(askedRounds(c).map((_, i) => i + 1));
        if (clarificationPhase(c) === "answered") expect(rounds.flatMap((r) => r.answers)).not.toContain(undefined);
      }),
    );
  });

  it("counts as changed since the doc was written only answers the writing could have seen", async () => {
    await fc.assert(
      fc.property(fc.array(round, { maxLength: 6 }), (rounds) => {
        const wrote = rounds.map((r) => r.answers.length === 0).lastIndexOf(true);
        const seen = rounds.slice(0, Math.max(0, wrote)).flatMap((r) => r.answers);
        const changed = seen.filter((minute) => minute !== undefined && minute > (rounds[wrote]?.wroteAt ?? 0)).length;

        expect(answersChangedSinceWritten(clarificationOf(rounds))).toBe(changed);
      }),
    );
  });
});
