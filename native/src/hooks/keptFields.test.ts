import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";

import { AppState } from "react-native";

import { liveQueries } from "@/lib/liveQuery";
import { dropAnswers, keepAnswersOf } from "@/lib/keptAnswers";
import { queryClient } from "@/lib/queryClient";
import { emptyPhone, keptRows } from "@/lib/sqliteFake";

jest.mock("expo-sqlite", () => jest.requireActual<typeof import("@/lib/sqliteFake")>("@/lib/sqliteFake").sqliteFake);

const LEAK = "hunter2";
const listeners = jest.mocked(AppState.addEventListener).mock.calls.map(([, change]) => change);

beforeAll(() => {
  const hooks = __dirname;
  for (const file of readdirSync(hooks)) {
    if (/Hooks\.tsx$/.test(file) && readFileSync(path.join(hooks, file), "utf8").includes("defineQuery(")) jest.requireActual(path.join(hooks, file));
  }
});

const startAnew = () => {
  queryClient.clear();
  dropAnswers(queryClient);
  keepAnswersOf({ host: "https://nexul.example.com", token: "ses_alice" });
};
beforeEach(startAnew);
afterAll(emptyPhone);

// What a restart finds after the definition's answer was read: the answer goes through the definition's own rule for what it keeps.
const keptOf = async (key: string, ...answers: unknown[]): Promise<string[]> => {
  const query = [...liveQueries()].find((q) => q.key === key);
  for (const [i, answer] of answers.entries()) {
    await queryClient.fetchQuery({ queryKey: [key, String(i)], queryFn: () => answer, meta: { kept: query?.kept, wordKeys: query?.wordKeys } });
  }
  listeners.forEach((change) => change("background"));
  return keptRows().map((row) => row.json);
};

// The server adds fields the phone's types don't name, so every kept definition is given an answer full of them.
test("no kept answer holds a field named like a secret, however the server nests it", async () => {
  const secrets = {
    env: { DATABASE_URL: LEAK }, overrides: { API_KEY: LEAK }, config_values: { key: LEAK }, secret: LEAK, new_secret: LEAK, token: LEAK,
    access_token: LEAK, password: LEAK, api_key: LEAK, private_key: LEAK, credential: LEAK, credentials: [LEAK], dsn: LEAK, arguments: { command: LEAK },
  };
  const row = { id: "x-1", ...secrets, nested: { deeper: [{ ...secrets }] } };
  const lists = { items: [row], people: [row], meetings: [row], comments: [row], questions: [row], breakers: [row] };
  // Only an answer keyed by people's own words may skip the net under the names, and its values are colours.
  expect([...liveQueries()].filter((query) => query.wordKeys).map(({ key }) => key)).toEqual(["getLabelColors"]);
  const kept = [...liveQueries()].filter((query) => query.kept && !query.wordKeys);
  expect(kept.length).toBeGreaterThan(60);

  for (const { key } of kept) {
    startAnew();
    const written = await keptOf(key, [row], { ...row, ...lists });

    expect({ key, written: written.length > 0, leaks: written.some((json) => json.includes(LEAK)) }).toEqual({ key, written: true, leaks: false });
  }
});

const step = { kind: "tool_result", summary: "Bash", detail: LEAK, at: "2026-12-30T10:00:00Z" };
const run = { id: "x-1", activity: [step], inputs: { key: LEAK }, outside_calls: [{ tool: LEAK }] };
const meeting = { id: "x-1", title: "Planning", link: `https://meet.example.com/1?pwd=${LEAK}` };

// Fields whose names give nothing away, each read from the server's own struct.
test.each<[string, unknown]>([
  ["getTrails", [run]],
  ["getChatMessages", [{ id: "x-1", body: "done", handoffs: [{ id: "h-1", steps: [step] }] }]],
  ["getDocComments", { conversation_id: "x-1", comments: [{ id: "x-1", handoffs: [{ id: "h-1", steps: [step] }] }] }],
  ["getMeetings", { meetings: [{ ...meeting }], occurrences: [] }],
  ["getMeeting", meeting],
  ["getDocFolders", [{ id: "x-1", name: "Handbook", public: { site: LEAK, url: `https://nexul.example.com/pub/${LEAK}/` } }]],
  ["getAutomation", { id: "x-1", name: "Nightly", config_values: { hook: LEAK }, run_inputs: { properties: { key: { default: LEAK } } } }],
  ["getAutomations", [{ id: "x-1", name: "Nightly", run_inputs: { properties: { key: { default: LEAK } } } }]],
  ["getStack", { id: "x-1", name: "api", command: ["--token", LEAK], mounts: [LEAK], degraded: [{ id: "d-1", output: LEAK }] }],
  ["getStackChecks", { checks: [{ id: "x-1", name: "web", path: `/health?key=${LEAK}` }] }],
  ["getStackCatalog", [{ id: "x-1", name: "api", build_source: { repo_owner: "acme", repo_name: "api", railpack: { build_command: `TOKEN=${LEAK} make` } } }]],
  ["getApplicablePlays", [{ id: "x-1", label: "Fix", inputs: [{ name: "key", type: "text", default: LEAK }] }]],
  ["getImports", [{ id: "x-1", report: { people: [], cursor: LEAK } }]],
  ["getComputers", [{ id: "x-1", name: "laptop", facts: { t3: { state: "ready" }, git_email: LEAK } }]],
])("%s leaves out what the phone doesn't show from a restart", async (key, answer) => {
  const [json = ""] = await keptOf(key, answer);

  expect(json).toContain("x-1");
  expect(json).not.toContain(LEAK);
});

test.each<[string, unknown, unknown]>([
  // Its keys are the project's own labels, which people may call anything.
  ["getLabelColors", { env: "blue", token: "red", bug: "green" }, { env: "blue", token: "red", bug: "green" }],
  // Published stays known, or the doc would look private until the server answers.
  ["getDocFolders", [{ id: "f-1", project_id: "p-1", name: "Help", public: { site: LEAK, url: LEAK, indexable: true } }, { id: "f-2", project_id: "p-1", name: "Notes" }],
    [{ id: "f-1", project_id: "p-1", name: "Help", public: { site: "", url: "", indexable: true } }, { id: "f-2", project_id: "p-1", name: "Notes" }]],
  // Run by hand stays known, or its row would read "No events".
  ["getAutomations", [{ id: "a-1", subscriptions: [], run_inputs: { properties: { key: { default: LEAK } } } }, { id: "a-2", subscriptions: ["ticket.created"], run_inputs: null }],
    [{ id: "a-1", subscriptions: [], run_inputs: true }, { id: "a-2", subscriptions: ["ticket.created"] }]],
])("%s keeps what its screen says from a restart", async (key, answer, expected) => {
  const [json = "null"] = await keptOf(key, answer);

  expect(JSON.parse(json)).toEqual(expected);
});

test("a run still going is left off the disk, where it would be said to be working long after it ended", async () => {
  const run = (id: string, state: string) => ({ id, state, target_type: "ticket", target_id: "t-1", activity: [] });

  const written = await keptOf("getTrails", [run("r-1", "running"), run("r-2", "waiting"), run("r-3", "done"), run("r-4", "failed")]);

  expect((JSON.parse(written[0] ?? "[]") as { id: string }[]).map(({ id }) => id)).toEqual(["r-3", "r-4"]);
});
