import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DocPublicRow } from "@/components/docs/DocPublicRow";
import { getDocFoldersKey } from "@/hooks/DocFolderHooks";
import { getDocKey } from "@/hooks/DocHooks";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Doc } from "@/models/Doc";
import type { DocFolder } from "@/models/DocFolder";
import { useSessionStore } from "@/stores/sessionStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockCopy = jest.fn((_text: string) => Promise.resolve(true));
jest.mock("expo-clipboard", () => ({ setStringAsync: (text: string) => mockCopy(text) }));

const doc = { id: "doc-1", project_id: "p-1", folder_id: "f-1", title: "Runbook" } as Doc;
const site = { site: "acme-help", url: "", indexable: false, published_by: "u-1", published_at: "2026-12-01T00:00:00Z" };
const folder = (published: boolean): DocFolder => ({ id: "f-1", project_id: "p-1", name: "Help", ...(published ? { public: site } : {}) });

const newClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

const renderRow = async (client = newClient(), shown: Doc = doc) => {
  await render(
    <QueryClientProvider client={client}>
      <DocPublicRow doc={shown} />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  useSessionStore.setState({ host: "https://nexul.example.com" });
  jest.mocked(api.get).mockReset();
});

describe("DocPublicRow", () => {
  test("folders that can't be read leave the doc without a mark", async () => {
    jest.mocked(api.get).mockRejectedValue(new ApiError(403, { message: "no access" }, "GET failed: 403"));
    await renderRow();

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/docs/folders?project_id=p-1"));
    await act(async () => {});
    expect(screen.queryByText("Public")).toBeNull();
  });

  test("an archived doc in a published folder shows no mark, since the public site answers it as missing", async () => {
    jest.mocked(api.get).mockResolvedValue([folder(true)]);
    await renderRow(newClient(), { ...doc, archived: true });

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/docs/folders?project_id=p-1"));
    await act(async () => {});
    expect(screen.queryByText("Public")).toBeNull();
  });

  test("Copy copies the page's whole address", async () => {
    jest.mocked(api.get).mockResolvedValue([folder(true)]);
    await renderRow();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Copy" }));

    expect(mockCopy).toHaveBeenCalledWith("https://nexul.example.com/pub/acme-help/doc-1");
  });

  test("a doc in a published folder shows Public with its page's whole address, and an unpublish frame takes it away", async () => {
    jest.mocked(api.get).mockResolvedValue([folder(true)]);
    const client = await renderRow();

    expect(await screen.findByText("Public")).toBeTruthy();
    expect(screen.getByText("https://nexul.example.com/pub/acme-help/doc-1")).toBeTruthy();

    jest.mocked(api.get).mockResolvedValue([folder(false)]);
    await act(async () => dispatch(client)({ topic: "doc.folder.updated", payload: { folder: folder(false), previous_name: "Help", previous_parent_id: "" } } as never));

    await waitFor(() => expect(screen.queryByText("Public")).toBeNull());
  });

  test("a folder kept from an earlier launch says Public without an address to open or copy, until the server gives it", async () => {
    let answer: (folders: DocFolder[]) => void = () => undefined;
    jest.mocked(api.get).mockReturnValue(new Promise((resolve) => (answer = resolve)));
    const client = newClient();
    client.setQueryData([getDocFoldersKey, "p-1"], [{ ...folder(true), public: { ...site, site: "" } }]);
    await renderRow(client);

    expect(screen.getByText("Public")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Copy" })).toBeNull();

    await act(async () => answer([folder(true)]));
    expect(await screen.findByText("https://nexul.example.com/pub/acme-help/doc-1")).toBeTruthy();
  });

  test("a deleted folder re-reads only the open docs that were in it, since their move sends no frame of its own", () => {
    const client = newClient();
    client.setQueryData([getDocKey, "doc-1"], doc);
    client.setQueryData([getDocKey, "doc-2"], { ...doc, id: "doc-2", folder_id: "f-2" });

    dispatch(client)({ topic: "doc.folder.deleted", payload: { folder: folder(false), moved_to_folder_id: "f-0" } } as never);

    expect(client.getQueryState([getDocKey, "doc-1"])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getDocKey, "doc-2"])?.isInvalidated).toBe(false);
  });
});
