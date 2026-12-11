import { beforeEach, describe, expect, it, vi } from "vitest";

// Records which watched modules the app's static import graph evaluates; anything evaluated here ships in the entry chunk.
const { evaluated, watch } = vi.hoisted(() => {
  const evaluated = new Set<string>();
  const watch = (name: string) => async (importOriginal: () => Promise<unknown>) => {
    evaluated.add(name);
    return importOriginal();
  };
  return { evaluated, watch };
});
const watched = [
  "@/pages/BoardPage",
  "@/pages/CalendarPage",
  "@/pages/ChatPage",
  "@/pages/DocsPage",
  "@/pages/LoginPage",
  "@/pages/TicketPage",
  "@/components/access/PermissionsPanel",
  "@/components/chat/ChannelSettingsDialog",
  "@tiptap/core",
  "@excalidraw/excalidraw",
  "@xyflow/react",
  "livekit-client",
  "shaders/react",
];

// Each case starts from an empty module graph, so what it records is its own import's and no earlier case's.
beforeEach(() => {
  vi.resetModules();
  evaluated.clear();
  for (const path of watched) vi.doMock(path, watch(path.replace(/^@\/(pages|components\/\w+)\//, "")));
});

// Importing the shell's whole module graph can pass vitest's 5s default under full-suite load.
const shellImport = 30_000;

describe("cold start graph", () => {
  it("loads the shell without any page, the permissions panel, channel settings, the rich text editor, the canvas, voice or the shader", async () => {
    await import("@/App");
    expect([...evaluated]).toEqual([]);
  }, shellImport);

  it("opens the inbox list without the ticket page or the rich text editor, which load when a ticket notification opens", async () => {
    await import("@/pages/InboxPage");
    expect([...evaluated]).toEqual([]);
  }, shellImport);

  it("paints chat before the rich text editor, which only the Agent's prose and note files wait for", async () => {
    await import("@/pages/ChatPage");
    expect([...evaluated]).toEqual(["ChatPage"]);
  }, shellImport);

  it("opens a doc without the whiteboard, which loads when its dialog opens", async () => {
    await import("@/pages/DocsPage");
    expect([...evaluated]).not.toContain("@excalidraw/excalidraw");
  }, shellImport);
});
