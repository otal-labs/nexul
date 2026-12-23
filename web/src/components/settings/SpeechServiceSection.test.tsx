import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { SpeechServiceSection } from "@/components/settings/SpeechServiceSection";
import type { SpeechService, SpeechServiceInput } from "@/models/CallNotes";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/hooks/useActionState", () => ({ useActionState: () => ({ state: "live" }) }));

let stored: SpeechService;

beforeEach(() => {
  stored = { set: false, url: "", model: "", has_key: false };
  vi.spyOn(api, "get").mockImplementation(() => Promise.resolve({ data: stored }));
  vi.spyOn(api, "put").mockImplementation((_url, body) => {
    const input = body as SpeechServiceInput;
    stored = { set: true, url: input.url, model: input.model || "whisper-1", has_key: stored.has_key || !!input.key };
    return Promise.resolve({ data: stored });
  });
});

it("sends a key once and never shows it again", async () => {
  const user = userEvent.setup();
  renderWithClient(<SpeechServiceSection />);
  await user.type(await screen.findByLabelText("Address", { selector: "input" }), "https://speech.example.com/v1");
  await user.type(screen.getByLabelText("Key", { selector: "input" }), "secret");
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(api.put).toHaveBeenLastCalledWith(expect.anything(), { url: "https://speech.example.com/v1", model: "", key: "secret" }));
  await waitFor(() => expect(screen.getByLabelText("Key", { selector: "input" })).toHaveValue(""));
  const model = screen.getByLabelText("Model", { selector: "input" });
  expect(model).toHaveValue("whisper-1");
  await user.type(model, "-large");
  await user.click(screen.getByRole("button", { name: /^Save/ }));
  await waitFor(() => expect(api.put).toHaveBeenLastCalledWith(expect.anything(), { url: "https://speech.example.com/v1", model: "whisper-1-large" }));
});
