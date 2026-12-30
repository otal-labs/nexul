import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { setStringAsync } from "expo-clipboard";
import { fireEvent, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { AuditChainScreen } from "@/components/audit/AuditChainScreen";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn() }) }));
jest.mock("expo-clipboard", () => ({ setStringAsync: jest.fn(async () => true) }));
jest.mock("@/hooks/useActionState", () => ({ useActionState: () => ({ state: "live" }) }));

const at = "2026-12-10T00:00:00Z";

const serve = (pages: Record<string, unknown>) =>
  jest.mocked(api.get).mockImplementation(async (path: string) => {
    if (path in pages) return pages[path];
    throw new ApiError(500, { message: `unexpected ${path}` }, "unexpected");
  });

const renderScreen = async () => {
  await render(
    <QueryClientProvider client={new QueryClient()}>
      <AuditChainScreen />
    </QueryClientProvider>,
  );
  fireEvent.press(screen.getByRole("button", { name: "Check chain" }));
};

describe("AuditChainScreen", () => {
  it("shows the plain refusal when the server won't let the viewer read the audit log", async () => {
    jest.mocked(api.get).mockRejectedValue(new ApiError(403, { message: "forbidden", code: "forbidden" }, "forbidden"));

    await renderScreen();

    expect(await screen.findByText("You can't read this instance's audit log.")).toBeTruthy();
    expect(screen.queryByText("Intact")).toBeNull();
  });

  it("names the broken row and offers no head to copy", async () => {
    serve({ "/api/audit/verify": { intact: false, checked: 6, break: { seq: 7, id: "a-7", reason: "changed" }, head: { seq: 6, hash: "aa", created_at: at } } });

    await renderScreen();

    expect(await screen.findByText("Broken at #7")).toBeTruthy();
    expect(screen.getByText("Row a-7: it, or the row before it, was changed")).toBeTruthy();
    expect(screen.queryByText("Copy head")).toBeNull();
  });

  it("walks every page to the head and copies seq:hash", async () => {
    serve({
      "/api/audit/verify": { intact: true, checked: 1000, next: 1000, head: { seq: 1000, hash: "aa", created_at: at } },
      "/api/audit/verify?after=1000": { intact: true, checked: 2, head: { seq: 1002, hash: "bb", created_at: at } },
    });

    await renderScreen();

    expect(await screen.findByText("Intact")).toBeTruthy();
    expect(screen.getByText("1,002 rows")).toBeTruthy();
    fireEvent.press(screen.getByRole("button", { name: "Copy head" }));
    expect(setStringAsync).toHaveBeenCalledWith("1002:bb");
  });
});
