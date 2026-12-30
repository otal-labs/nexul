import { chmodSync, existsSync, writeFileSync } from "node:fs";
import path from "node:path";

import { DatabaseSync } from "node:sqlite";

import { emptyPhone, keptFile, keptRows } from "@/lib/sqliteFake";

jest.mock("expo-sqlite", () => jest.requireActual<typeof import("@/lib/sqliteFake")>("@/lib/sqliteFake").sqliteFake);

const mockApp = { build: "12", updateId: "update-1" as string | null, builtAt: undefined as string | undefined };
jest.mock("expo-application", () => ({ nativeBuildVersion: mockApp.build }));
jest.mock("expo-updates", () => ({ updateId: mockApp.updateId }));
jest.mock("expo-constants", () => ({ __esModule: true, default: { expoConfig: { extra: { builtAt: mockApp.builtAt } } } }));

// The app going to the background, for the newest launch.
const mockAppState = { change: (_status: string) => undefined as void };
jest.mock("react-native", () => ({
  AppState: { addEventListener: (_type: string, change: (status: string) => void) => void (mockAppState.change = change) },
}));

const alice = { host: "https://nexul.example.com", token: "ses_alice" };
const bob = { host: "https://nexul.example.com", token: "ses_bob" };

interface Row {
  id: string;
  title: string;
}
const rows = (...titles: string[]): Row[] => titles.map((title, i) => ({ id: `r${i}`, title }));

// A cold start: every module is loaded anew, and only the phone's disk is what the last launch left.
const launch = (session: typeof alice | null = alice) => {
  const modules = {} as {
    kept: typeof import("@/lib/keptAnswers");
    live: typeof import("@/lib/liveQuery");
    client: import("@tanstack/react-query").QueryClient;
    query: typeof import("@tanstack/react-query");
    ApiError: typeof import("@/api/errors").ApiError;
  };
  jest.isolateModules(() => {
    modules.kept = jest.requireActual("@/lib/keptAnswers");
    modules.live = jest.requireActual("@/lib/liveQuery");
    modules.client = jest.requireActual<typeof import("@/lib/queryClient")>("@/lib/queryClient").queryClient;
    modules.query = jest.requireActual("@tanstack/react-query");
    modules.ApiError = jest.requireActual<typeof import("@/api/errors")>("@/api/errors").ApiError;
  });
  const { kept, live, client, query } = modules;
  kept.keepAnswersOf(session);
  const fetch = jest.fn<Promise<Row[]>, [string]>(() => new Promise(() => undefined));
  const plain = live.defineQuery({ key: "getRows", fetch, refreshes: {} });
  const pushed = live.defineQuery({ key: "getPushedRows", fetch, refreshes: { "ticket.deleted": "all" }, untilPushed: true });
  const secret = live.defineQuery({ key: "getSecretRows", fetch, refreshes: {}, kept: false });
  type Options = ReturnType<typeof plain.options>;
  return {
    ...modules,
    fetch,
    plain,
    pushed,
    secret,
    // A screen opening on the query; what it shows in its first render is what the observer answers at once.
    open: (options: Options) => {
      const observer = new query.QueryObserver(client, options);
      const first = observer.getOptimisticResult(client.defaultQueryOptions(options)).data;
      const close = observer.subscribe(() => undefined);
      return { first, close, shown: () => observer.getCurrentResult() };
    },
    background: () => mockAppState.change("background"),
  };
};

const settle = () => jest.advanceTimersByTimeAsync(0);

// One launch that reads the rows and leaves them on disk.
const keepRows = async (titles = ["Ship it"], session = alice) => {
  const app = launch(session);
  app.fetch.mockResolvedValue(rows(...titles));
  app.open(app.plain.options("w1"));
  app.open(app.pushed.options("w1"));
  await settle();
  app.background();
  return app;
};

let warn: jest.SpyInstance;

beforeEach(() => {
  jest.useFakeTimers({ now: new Date("2026-12-30T10:00:00Z") });
  emptyPhone();
  Object.assign(mockApp, { build: "12", updateId: "update-1", builtAt: undefined });
  warn = jest.spyOn(console, "warn").mockImplementation(() => undefined);
});

afterEach(() => {
  warn.mockRestore();
  jest.useRealTimers();
});

afterAll(emptyPhone);

describe("a cold start", () => {
  test.each(["plain", "pushed"] as const)("shows a %s query's last answer in the first render and reads it once behind it", async (kind) => {
    await keepRows();
    const app = launch();
    app.fetch.mockResolvedValue(rows("Ship it", "Test it"));

    const screen = app.open(app[kind].options("w1"));

    expect(screen.first).toEqual(rows("Ship it"));
    expect(app.fetch).toHaveBeenCalledTimes(1);
    await settle();
    expect(screen.shown().data).toEqual(rows("Ship it", "Test it"));
    expect(app.fetch).toHaveBeenCalledTimes(1);
  });

  test("reads a query cached until pushed again on every open until the server has answered, and not after", async () => {
    await keepRows();
    const app = launch();
    app.fetch.mockRejectedValue(new app.ApiError(400, null, "failed"));
    app.open(app.pushed.options("w1")).close();
    await settle();
    // A frame patches what is shown; the frames sent before this launch are still missing from it.
    app.client.setQueryData(app.pushed.options("w1").queryKey, rows("Renamed"));

    app.fetch.mockResolvedValue(rows("Renamed", "Test it"));
    app.open(app.pushed.options("w1")).close();
    await settle();
    app.open(app.pushed.options("w1"));

    expect(app.fetch).toHaveBeenCalledTimes(2);
  });

  test("shows nothing of an answer the app was told not to keep", async () => {
    const app = launch();
    app.fetch.mockResolvedValue(rows("one-time address"));
    app.open(app.secret.options("w1"));
    await settle();
    app.background();

    expect(keptRows()).toEqual([]);
  });

  test("keeps the file where iOS makes no backup of it", async () => {
    await keepRows();

    expect(existsSync(keptFile)).toBe(true);
  });
});

describe("what is written", () => {
  test("a reply streaming in is written once, after it stops", async () => {
    const app = launch();
    app.fetch.mockResolvedValue(rows(""));
    app.open(app.plain.options("w1"));
    await settle();
    app.background();
    const key = app.plain.options("w1").queryKey;
    const stringify = jest.spyOn(JSON, "stringify");
    const written = () => stringify.mock.calls.filter(([value]) => Array.isArray(value) && typeof value[0] === "object").length;

    for (let i = 1; i <= 200; i++) {
      app.client.setQueryData(key, rows("word ".repeat(i)));
      await jest.advanceTimersByTimeAsync(20);
    }
    expect(written()).toBe(0);
    await jest.advanceTimersByTimeAsync(2_000);

    expect(written()).toBe(1);
    stringify.mockRestore();
    expect(JSON.parse(keptRows()[0]?.json ?? "")).toEqual(rows("word ".repeat(200)));
  });

  test("a thread that never goes quiet is written every 30 seconds, not once per change and not never", async () => {
    const app = launch();
    app.fetch.mockResolvedValue(rows(""));
    app.open(app.plain.options("w1"));
    await settle();
    app.background();
    const key = app.plain.options("w1").queryKey;
    const stringify = jest.spyOn(JSON, "stringify");

    for (let i = 1; i <= 65; i++) {
      app.client.setQueryData(key, rows(`change ${i}`));
      await jest.advanceTimersByTimeAsync(1_000);
    }

    expect(stringify.mock.calls.filter(([value]) => Array.isArray(value) && typeof value[0] === "object")).toHaveLength(2);
    stringify.mockRestore();
  });

  test("large answers are written one per idle moment, and all at once when the app goes away", async () => {
    const idle: (() => void)[] = [];
    const whenIdle = jest.spyOn(globalThis, "requestIdleCallback").mockImplementation((run) => idle.push(() => run({ didTimeout: false, timeRemaining: () => 0 })));
    const app = launch();
    app.fetch.mockImplementation(async (id) => rows(id + "x".repeat(id.startsWith("big") ? 300_000 : 10)));
    const open = async (...ids: string[]) => {
      ids.forEach((id) => app.open(app.plain.options(id)));
      await settle();
    };
    const written = () => keptRows().map((row) => JSON.parse(row.hash)[1] as string);

    await open("small1", "big1", "big2", "small2", "big3", "big4");
    await jest.advanceTimersByTimeAsync(2_000);
    idle.shift()?.();
    expect(written()).toEqual(["big1", "small1"]);
    idle.shift()?.();
    expect(written()).toEqual(["big1", "big2", "small1"]);
    app.background();
    expect(written()).toEqual(["big1", "big2", "big3", "big4", "small1", "small2"]);
    whenIdle.mockRestore();
  });

  test("an answer that was over the limit is not turned into JSON again after every change", async () => {
    const app = launch();
    app.fetch.mockResolvedValue(rows("x".repeat(1_600_000)));
    app.open(app.plain.options("w1"));
    await settle();
    app.background();
    const stringify = jest.spyOn(JSON, "stringify");
    app.client.setQueryData(app.plain.options("w1").queryKey, rows("y".repeat(1_600_000)));
    app.background();

    expect(stringify.mock.calls.filter(([value]) => Array.isArray(value) && typeof value[0] === "object")).toEqual([]);
    stringify.mockRestore();
  });

  test("past 40 MB the least recently used go first", async () => {
    const app = launch();
    app.fetch.mockImplementation(async (id) => rows(id + "x".repeat(1_400_000)));
    for (let i = 0; i < 40; i++) {
      app.open(app.plain.options(`n${i}`)).close();
      await jest.advanceTimersByTimeAsync(10);
      app.background();
    }

    const kept = keptRows();
    expect(kept.reduce((total, row) => total + row.json.length, 0)).toBeLessThanOrEqual(40_000_000);
    expect(kept.map((row) => row.hash)).toContain('["getRows","n39"]');
    expect(kept.map((row) => row.hash)).not.toContain('["getRows","n0"]');
    expect(kept.length).toBeGreaterThan(20);
  });

  test("an answer that can't be written costs only itself", async () => {
    const app = launch();
    app.fetch.mockResolvedValue(rows("Ship it"));
    const circular: Row & { self?: unknown } = { id: "r1", title: "loop" };
    circular.self = circular;
    app.open(app.plain.options("w1"));
    app.open(app.plain.options("w2"));
    await settle();
    app.client.setQueryData(app.plain.options("w1").queryKey, [circular]);
    app.background();

    expect(keptRows().map((row) => row.hash)).toEqual(['["getRows","w2"]']);
  });

  test("a refetch that answers the same writes nothing", async () => {
    await keepRows();
    await jest.advanceTimersByTimeAsync(60_000);
    const app = launch();
    app.fetch.mockResolvedValue(rows("Ship it"));
    app.open(app.plain.options("w1"));
    await settle();
    const before = keptRows().map((row) => row.updated_at);
    await jest.advanceTimersByTimeAsync(5_000);
    app.background();

    expect(keptRows().map((row) => row.updated_at)).toEqual(before);
  });

  test("an answer over the size limit takes the smaller one kept before it away", async () => {
    await keepRows();
    const app = launch();
    app.fetch.mockResolvedValue(rows("x".repeat(1_600_000)));
    app.open(app.plain.options("w1"));
    await settle();
    app.background();

    expect(keptRows().map((row) => row.hash)).toEqual(['["getPushedRows","w1"]']);
  });

  test("an answer unused for 30 days goes, and one opened since stays", async () => {
    await keepRows();
    jest.setSystemTime(new Date("2027-01-20T10:00:00Z"));
    const opened = launch();
    opened.open(opened.plain.options("w1"));
    opened.background();
    jest.setSystemTime(new Date("2027-02-05T10:00:00Z"));

    const app = launch();
    app.open(app.plain.options("w1"));
    app.background();

    expect(keptRows().map((row) => row.hash)).toEqual(['["getRows","w1"]']);
  });

  test("past 400 answers the least recently used go first", async () => {
    const app = launch();
    app.fetch.mockImplementation(async (id) => rows(id));
    for (let i = 0; i < 400; i++) app.open(app.plain.options(`n${i}`)).close();
    await settle();
    app.background();
    await jest.advanceTimersByTimeAsync(1_000);

    const next = launch();
    // Opened and never answered, so only the opening says it was used.
    next.open(next.plain.options("n0"));
    next.fetch.mockResolvedValue(rows("new"));
    next.open(next.plain.options("n400"));
    await settle();
    next.background();

    const kept = keptRows().map((row) => row.hash);
    expect(kept).toHaveLength(400);
    expect(kept).toEqual(expect.arrayContaining(['["getRows","n0"]', '["getRows","n400"]']));
  });
});

describe("whose answers they are", () => {
  test("signing out leaves nothing on disk, and an answer that lands after it is not written", async () => {
    const app = await keepRows();
    let answer: (value: Row[]) => void = () => undefined;
    app.fetch.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    app.open(app.plain.options("w2"));

    app.kept.keepAnswersOf(null);
    app.kept.dropAnswers(app.client);
    expect(existsSync(keptFile)).toBe(false);

    answer(rows("late"));
    await settle();
    app.background();
    await jest.advanceTimersByTimeAsync(5_000);
    expect(keptRows()).toEqual([]);
  });

  test("another account reads nothing, even where the wipe failed", async () => {
    const app = await keepRows();
    // No journal can be made and no file deleted, so neither half of the wipe works.
    chmodSync(path.dirname(keptFile), 0o555);
    app.kept.keepAnswersOf(null);
    app.kept.dropAnswers(app.client);
    chmodSync(path.dirname(keptFile), 0o755);
    expect(keptRows()).toHaveLength(2);

    const next = launch(bob);

    expect(next.open(next.plain.options("w1")).first).toBeUndefined();
  });

  test.each([
    ["another build", { build: "13" }],
    ["another update", { updateId: "update-2" }],
  ])("%s reads nothing the last one wrote", async (_name, change) => {
    await keepRows();
    Object.assign(mockApp, change);

    const app = launch();

    expect(app.open(app.plain.options("w1")).first).toBeUndefined();
  });

  test("a build without an update of its own reads nothing another such build wrote, and one that can't be told apart keeps nothing", async () => {
    Object.assign(mockApp, { updateId: null, builtAt: "10:00" });
    await keepRows();
    expect(keptRows()).toHaveLength(2);
    const same = launch();
    expect(same.open(same.plain.options("w1")).first).toEqual(rows("Ship it"));

    mockApp.builtAt = "11:00";
    const next = launch();
    expect(next.open(next.plain.options("w1")).first).toBeUndefined();

    emptyPhone();
    mockApp.builtAt = undefined;
    await keepRows();
    expect(keptRows()).toEqual([]);
  });

  test("an answer refused after it was read is kept again once the server gives the same", async () => {
    const app = await keepRows();
    const { queryKey } = app.plain.options("w1");
    app.fetch.mockRejectedValue(new app.ApiError(404, null, "refused"));
    await app.client.invalidateQueries({ queryKey });
    app.fetch.mockResolvedValue(rows("Ship it"));
    await app.client.invalidateQueries({ queryKey });
    app.background();

    expect(keptRows().map((row) => row.hash)).toContain('["getRows","w1"]');
  });

  test("an answer refused after it was read is not written back by a change", async () => {
    const app = await keepRows();
    const { queryKey } = app.plain.options("w1");
    app.fetch.mockRejectedValue(new app.ApiError(403, null, "refused"));
    await app.client.invalidateQueries({ queryKey });
    app.client.setQueryData(queryKey, (old: Row[] | undefined) => old && [...old, { id: "r9", title: "from a frame" }]);
    app.background();
    expect(keptRows().map((row) => row.hash)).toEqual(['["getPushedRows","w1"]']);
  });

  test.each([401, 403, 404])("a %i takes a kept answer off the screen and the disk", async (status) => {
    await keepRows();
    const app = launch();
    app.fetch.mockRejectedValue(new app.ApiError(status, null, "refused"));
    const screen = app.open(app.plain.options("w1"));
    await settle();

    expect(screen.shown()).toMatchObject({ data: undefined, status: "error" });
    expect(keptRows().map((row) => row.hash)).toEqual(['["getPushedRows","w1"]']);
  });
});

describe("a store that fails is an empty one", () => {
  test("JSON that doesn't parse", async () => {
    await keepRows();
    const db = new DatabaseSync(keptFile);
    db.exec("UPDATE answers SET json = '[{'");
    db.close();
    const app = launch();

    expect(app.open(app.plain.options("w1")).first).toBeUndefined();
  });

  test("a damaged file, which the launch after it replaces", async () => {
    await keepRows();
    writeFileSync(keptFile, "not a database".repeat(1_000));
    const app = launch();
    expect(app.open(app.plain.options("w1")).first).toBeUndefined();

    await keepRows(["Ship it again"]);
    const next = launch();

    expect(next.open(next.plain.options("w1")).first).toEqual(rows("Ship it again"));
  });

  test("a disk that takes no write", async () => {
    await keepRows();
    const app = launch();
    app.fetch.mockResolvedValue(rows("Test it"));
    const screen = app.open(app.plain.options("w1"));
    await settle();
    chmodSync(path.dirname(keptFile), 0o555);

    expect(() => app.background()).not.toThrow();
    chmodSync(path.dirname(keptFile), 0o755);

    expect(screen.shown().data).toEqual(rows("Test it"));
  });
});
