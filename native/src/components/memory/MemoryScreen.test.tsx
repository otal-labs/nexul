import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { MemoryScreen } from "@/components/memory/MemoryScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Memory } from "@/models/Memory";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("@/components/docs/DocBody", () => ({ DocBody: () => null }));
jest.mock("expo-router", () => ({ useLocalSearchParams: () => ({ id: "m-1" }), useRouter: () => ({ back: jest.fn() }) }));

const edited: Memory = {
  id: "m-1",
  workspace_id: "ws-1",
  project_id: "p-1",
  title: "Deploy checklist",
  when_to_use: "Before a deploy",
  body: "",
  version: 4,
  updated_at: "2026-12-20T10:00:00Z",
  state: "published",
  unpublished_changes: true,
  published_version: 3,
};

let memory: Memory;
let client: QueryClient;

const renderScreen = () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  memory = edited;
  jest.mocked(api.get).mockReset();
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/memories/m-1") return memory;
    if (url === "/api/projects/p-1") return { id: "p-1", name: "Acme App", prefix: "ACME" };
    throw new Error(`unexpected ${url}`);
  });
});

test("a viewer the server refuses gets the plain refusal", async () => {
  jest.mocked(api.get).mockRejectedValue(new ApiError(404, { message: "not found" }, "GET failed: 404"));
  await renderScreen();

  expect(await screen.findByText("This memory doesn't exist or you can't read it.")).toBeTruthy();
});

test("an edit agents don't read yet shows the web's line and where to publish, with no Publish here", async () => {
  await renderScreen();

  expect(await screen.findByText("Unpublished changes · agents read version 3")).toBeTruthy();
  expect(screen.getByText("Publish it from the web app.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: /publish/i })).toBeNull();
});

test("a publish frame for this memory turns its line to Published", async () => {
  await renderScreen();
  expect(await screen.findByText("Unpublished changes · agents read version 3")).toBeTruthy();

  memory = { ...edited, unpublished_changes: false, published_version: 4 };
  await act(async () => dispatch(client)({ topic: "memory.published", type: "event", payload: { memory: { ...memory } } }));

  expect(await screen.findByText("Published")).toBeTruthy();
  expect(screen.queryByText("Publish it from the web app.")).toBeNull();
});
