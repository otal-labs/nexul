import { beforeEach, describe, expect, it, vi } from "vitest";

// A fresh copy of the module is another tab: its own memory over the localStorage every tab shares.
const openTab = async () => {
  vi.resetModules();
  return (await import("@/stores/chatDraftStore")).useChatDraftStore;
};

const storedDrafts = () => JSON.parse(localStorage.getItem("chat-drafts") ?? "{}").state;

// The browser tells every other tab of a write; jsdom, one window, doesn't.
const tellOtherTabs = (key: string) => window.dispatchEvent(new StorageEvent("storage", { key, newValue: localStorage.getItem(key) }));

describe("chat drafts in two tabs", () => {
  beforeEach(() => localStorage.clear());

  it("keeps a draft typed in one tab when the other, opened before it, saves its own", async () => {
    const a = await openTab();
    const b = await openTab();
    a.getState().claim("u-alice");
    a.getState().setDraft("c-1", "half a page of notes");
    a.getState().setAgentComputer("c-1", "laptop");
    b.getState().setDraft("c-2", "ok");
    b.getState().setAgentComputer("c-2", "desktop");
    b.getState().claim("u-alice");
    expect(storedDrafts()).toEqual({ drafts: { "c-1": "half a page of notes", "c-2": "ok" }, agentComputers: { "c-1": "laptop", "c-2": "desktop" }, owner: "u-alice" });
  });

  it("shows a draft typed in another tab, and drops it once it is sent there", async () => {
    const a = await openTab();
    const b = await openTab();
    a.getState().setDraft("c-1", "half a thought");
    tellOtherTabs("chat-drafts");
    expect(b.getState().drafts).toEqual({ "c-1": "half a thought" });
    a.getState().setDraft("c-1", "");
    tellOtherTabs("chat-drafts");
    expect(b.getState().drafts).toEqual({});
  });

  it("a tab left on the last account neither saves into the next one's drafts nor shows them", async () => {
    const alice = await openTab();
    alice.getState().claim("u-alice");
    alice.getState().setDraft("c-1", "alice's notes");
    const bob = await openTab();
    bob.getState().claim("u-bob");
    bob.getState().setDraft("c-1", "bob's reply");
    tellOtherTabs("chat-drafts");
    alice.getState().setDraft("c-2", "still typing");

    expect(alice.getState().drafts).toEqual({ "c-1": "alice's notes", "c-2": "still typing" });
    expect(storedDrafts()).toEqual({ drafts: { "c-1": "bob's reply" }, agentComputers: {}, owner: "u-bob" });
  });
});

it("a doc pinned in one tab stays pinned when another tab pins its own", async () => {
  localStorage.clear();
  const open = async () => {
    vi.resetModules();
    return (await import("@/stores/pinnedDocStore")).usePinnedDocStore;
  };
  const a = await open();
  const b = await open();
  a.getState().togglePin("ws-1", "doc-1");
  tellOtherTabs("doc-pins");
  b.getState().togglePin("ws-1", "doc-2");
  expect(JSON.parse(localStorage.getItem("doc-pins") ?? "{}").state.pinned).toEqual({ "ws-1": ["doc-2", "doc-1"] });
});
