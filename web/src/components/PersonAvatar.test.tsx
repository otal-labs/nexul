import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ProfileAvatarPreview } from "@/components/auth/ProfileAvatarPreview";
import { PersonAvatar } from "@/components/PersonAvatar";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(async () => ({ data: new Blob() })) } }));

const requested = async (ui: React.ReactElement) => {
  vi.mocked(api.get).mockClear();
  render(<QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>);
  await waitFor(() => expect(api.get).toHaveBeenCalledOnce());
  return vi.mocked(api.get).mock.calls[0]?.[0];
};

const fallback = (ui: React.ReactElement) => {
  const { container } = render(ui);
  fireEvent.error(container.querySelector("img")!);
};

describe("PersonAvatar", () => {
  it("takes a missing picture's initials from the display name, so two people sharing a first letter differ", () => {
    fallback(<PersonAvatar login="alice_nw" name="Alice Moreau" label="Alice Moreau" src="/a.png" />);
    expect(screen.getByTitle("Alice Moreau")).toHaveTextContent("AM");
  });

  it("falls back to the login's initial without a display name", () => {
    fallback(<PersonAvatar login="alice_nw" name="" src="/a.png" />);
    expect(screen.getByTitle("alice_nw")).toHaveTextContent(/^A$/);
  });

  it("paints the person's fill while the picture loads and drops it once the picture lands", () => {
    render(<PersonAvatar login="alice_nw" name="Alice Moreau" label="Alice Moreau" src="/a.png" />);
    const frame = screen.getByTitle("Alice Moreau").parentElement!;
    expect(frame.style.backgroundColor).not.toBe("");
    fireEvent.load(screen.getByTitle("Alice Moreau"));
    expect(frame.style.backgroundColor).toBe("");
  });

  // An uploaded animated GIF weighed 1.4 MB, most of a cold home load's bytes, to draw at 20 to 32px.
  it("asks the server for a 64px still of an uploaded picture, so a small avatar never downloads the upload", async () => {
    expect(await requested(<PersonAvatar login="alice" name="Alice" src="/api/people/u1/avatar?v=abc" />)).toBe("/api/people/u1/avatar?v=abc&size=64");
  });

  it("loads the upload itself on the profile preview, so an animated picture still animates there", async () => {
    expect(await requested(<ProfileAvatarPreview login="alice" name="Alice" src="/api/people/u1/avatar?v=abc" />)).toBe("/api/people/u1/avatar?v=abc");
  });
});
