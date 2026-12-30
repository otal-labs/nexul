import { loadNextScreens } from "@/components/nextScreens";

test("nothing loads before the phone is idle, then one screen each time it is, and none once it is told to stop", () => {
  const loaded: string[] = [];
  const idle: (() => void)[] = [];
  const own = { requestIdleCallback: globalThis.requestIdleCallback, cancelIdleCallback: globalThis.cancelIdleCallback };
  Object.assign(globalThis, { requestIdleCallback: (run: () => void) => idle.push(run), cancelIdleCallback: (id: number) => void (idle[id - 1] = () => undefined) });
  try {
    const stop = loadNextScreens(["ticket", "thread", "board"].map((name) => () => loaded.push(name)));
    expect(loaded).toEqual([]);
    idle[0]?.();
    expect(loaded).toEqual(["ticket"]);
    idle[1]?.();
    expect(loaded).toEqual(["ticket", "thread"]);

    stop();
    idle[2]?.();
    expect(loaded).toEqual(["ticket", "thread"]);
  } finally {
    Object.assign(globalThis, own);
  }
});
