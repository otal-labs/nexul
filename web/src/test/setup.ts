import { configureGlobal } from "fast-check";
import { afterEach, beforeEach, vi } from "vitest";

import { cancelBursts } from "@nexul/client-core/afterBurst";

// FAST_CHECK_NUM_RUNS raises every property's run count for a longer run; a pull request keeps fast-check's 100.
configureGlobal({ numRuns: Number(import.meta.env.FAST_CHECK_NUM_RUNS) || 100 });

// Every store made with create() goes back to its initial state after each test, so no test reads what another left.
const storeResets = vi.hoisted(() => new Set<() => void>());
vi.mock("zustand", async (importOriginal) => {
  const zustand = await importOriginal<typeof import("zustand")>();
  type Initializer = import("zustand").StateCreator<unknown>;
  const track = (initializer: Initializer) => {
    const store = zustand.create(initializer);
    storeResets.add(() => store.setState(store.getInitialState(), true));
    return store;
  };
  const create = (initializer?: Initializer) => (initializer ? track(initializer) : track);
  return { ...zustand, create };
});

// react-confirm keeps its open dialogs in module state, so one a test leaves open would render again in the next test's root.
const openDialogs = vi.hoisted(() => new Map<string, (key: string) => void>());
vi.mock("react-confirm", async (importOriginal) => {
  const confirm = await importOriginal<typeof import("react-confirm")>();
  const mounter = confirm.createReactTreeMounter();
  const tracked: typeof mounter = {
    ...mounter,
    mount: (...args) => {
      const key = mounter.mount(...args);
      openDialogs.set(key, mounter.unmount);
      return key;
    },
    unmount: (key) => {
      openDialogs.delete(key);
      mounter.unmount(key);
    },
  };
  const createConfirmation = confirm.createConfirmationCreater(tracked);
  return { ...confirm, ContextAwareConfirmation: { createConfirmation, ConfirmationRoot: confirm.createMountPoint(tracked) } };
});

afterEach(() => {
  cancelBursts();
  for (const reset of storeResets) reset();
  for (const [key, unmount] of openDialogs) unmount(key);
  openDialogs.clear();
});

// A pure-logic test opts out of jsdom with a node environment docblock and gets none of the DOM setup below.
const hasDom = typeof document !== "undefined";

if (hasDom) {
  await import("@testing-library/jest-dom/vitest");
  const { cleanup, configure } = await import("@testing-library/react");
  const { useWorkspaceStore } = await import("@/stores/workspaceStore");

  // Whole-app imports and lazy dialogs can outlive the 1s default under load; 3s keeps genuine hangs visible.
  configure({ asyncUtilTimeout: 3000 });

  // Every test renders inside the workspace whose slug is "acme" unless it picks another.
  beforeEach(() => {
    useWorkspaceStore.setState({ selectedWorkspaceSlug: "acme" });
  });

  // Radix portals leave scroll locks and aria-hidden marks when unmounted mid-open; scrub after every test.
  afterEach(() => {
    document.body.style.pointerEvents = "";
    document.body.removeAttribute("data-scroll-locked");
    for (const el of document.querySelectorAll("[data-aria-hidden]")) {
      el.removeAttribute("aria-hidden");
      el.removeAttribute("data-aria-hidden");
    }
  });

  afterEach(() => {
    cleanup();
  });
}

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}

if (typeof globalThis.ResizeObserver === "undefined") {
  globalThis.ResizeObserver = ResizeObserverStub as unknown as typeof ResizeObserver;
}

// jsdom lays nothing out, so everything a test renders counts as on screen.
class IntersectionObserverStub {
  constructor(private readonly report: IntersectionObserverCallback) {}
  observe(target: Element) {
    this.report([{ target, isIntersecting: true } as IntersectionObserverEntry], this as unknown as IntersectionObserver);
  }
  unobserve() {}
  disconnect() {}
}

if (typeof globalThis.IntersectionObserver === "undefined") {
  globalThis.IntersectionObserver = IntersectionObserverStub as unknown as typeof IntersectionObserver;
}

// jsdom has no WebSocket; stub it so signed-in tests don't dial the real API origin.
class WebSocketStub {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSING = 2;
  static CLOSED = 3;
  readyState: number = WebSocketStub.CONNECTING;
  url: string;
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: unknown) => void) | null = null;
  onclose: ((ev: unknown) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  constructor(url: string) {
    this.url = url;
  }
  close() {}
  send() {}
}

if (typeof globalThis.WebSocket === "undefined") {
  globalThis.WebSocket = WebSocketStub as unknown as typeof WebSocket;
}

// ProseMirror relies on client rects jsdom doesn't implement; stub them so the editor can mount in tests.
const zeroRect = (): DOMRect => ({
  x: 0,
  y: 0,
  top: 0,
  left: 0,
  right: 0,
  bottom: 0,
  width: 0,
  height: 0,
  toJSON: () => ({}),
}) as DOMRect;

const zeroRects = (): DOMRectList => ({
  length: 0,
  item: () => null,
  [Symbol.iterator]: [][Symbol.iterator],
}) as DOMRectList;

if (typeof Range !== "undefined") {
  Range.prototype.getBoundingClientRect ??= () => zeroRect();
  Range.prototype.getClientRects ??= () => zeroRects();
}
if (typeof Element !== "undefined") {
  Element.prototype.getBoundingClientRect ??= () => zeroRect();
  Element.prototype.getClientRects ??= () => zeroRects();
}
if (typeof document !== "undefined" && document.createRange) {
  document.createRange = () => {
    const range = new Range();
    return range;
  };
}

// ProseMirror resolves pointer coordinates via the document; jsdom lacks these.
if (typeof document !== "undefined") {
  document.elementFromPoint ??= () => null;
  document.caretRangeFromPoint ??= () => null;
  document.caretPositionFromPoint ??= () => null;
}

// Radix Select needs pointer-capture APIs and scrollIntoView, neither of which jsdom implements.
if (hasDom && typeof Element.prototype.hasPointerCapture === "undefined") {
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.setPointerCapture = () => {};
  Element.prototype.releasePointerCapture = () => {};
}
if (hasDom && typeof Element.prototype.scrollIntoView === "undefined") {
  Element.prototype.scrollIntoView = () => {};
}
