import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { SpeechServiceSection } from "@/components/settings/SpeechServiceSection";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }));

vi.mock("@/api/client", () => ({ api: mocks, errorMessage: (err: unknown) => (err as Error).message }));

it("saves an address only after silence sent to it came back as text", async () => {
  const user = userEvent.setup();
  const typed = { url: "https://speech.example.com/v1", model: "whisper-1", key: "secret" };
  mocks.get.mockResolvedValue({ data: { url: "", model: "", key_set: false } });
  renderWithClient(<SpeechServiceSection />);
  expect(await screen.findByText(/everyone is included unless they opt out, and what they say is sent to this address/)).toBeVisible();

  await user.click(screen.getByRole("button", { name: "Set an address" }));
  const dialog = await screen.findByRole("dialog");
  await user.type(within(dialog).getByLabelText("Address"), typed.url);
  await user.type(within(dialog).getByLabelText("Model"), typed.model);
  await user.type(within(dialog).getByLabelText("Key"), typed.key);
  mocks.post.mockResolvedValueOnce({ data: { took_ms: 21 } });
  await user.click(within(dialog).getByRole("button", { name: "Test" }));
  expect(await within(dialog).findByText("Answered in 21 ms")).toBeVisible();
  expect(mocks.post).toHaveBeenCalledWith("/api/instance/speech-service/test", typed);

  mocks.put.mockResolvedValue({ data: { url: typed.url, model: typed.model, key_set: true } });
  await user.click(await within(dialog).findByRole("button", { name: "Save" }));
  await waitFor(() => expect(mocks.put).toHaveBeenCalledWith("/api/instance/speech-service", typed));
  expect(await screen.findByText(typed.url)).toBeVisible();
  expect(screen.getByText("On")).toBeVisible();
});
