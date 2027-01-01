import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { EmojiPickerPopover } from "@/components/chat/EmojiPickerPopover";
import { useRecentEmojiStore } from "@/stores/recentEmojiStore";

import data from "../../../public/emojibase/en/data.json?raw";
import messages from "../../../public/emojibase/en/messages.json?raw";

const emojis = JSON.parse(data) as { emoji: string }[];
const { groups } = JSON.parse(messages) as { groups: { key: string; message: string }[] };
const party = "\u{1f389}";

const openPicker = async (mine?: string[]) => {
  const onPick = vi.fn();
  render(
    <EmojiPickerPopover onPick={onPick} {...(mine && { mine })}>
      <button type="button">Pick</button>
    </EmojiPickerPopover>,
  );
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Pick" }));
  return { user, onPick };
};

describe("EmojiPickerPopover", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn(() => new Promise(() => {})));
    useRecentEmojiStore.setState({ recent: [] });
  });
  afterEach(() => vi.unstubAllGlobals());

  it("offers the quick reactions first, marks yours, and closes on a pick", async () => {
    const { user, onPick } = await openPicker([party]);
    const quick = within(screen.getByRole("group", { name: "Quick reactions" }));
    expect(quick.getByRole("button", { pressed: true })).toHaveTextContent(party);
    await user.click(quick.getByText(party));
    expect(onPick).toHaveBeenCalledExactlyOnceWith(party);
    expect(screen.queryByRole("group", { name: "Quick reactions" })).not.toBeInTheDocument();
  });

  it("spells each quick reaction the way the served data does, so it joins the chip a picked one made", async () => {
    await openPicker([]);
    const known = new Set(emojis.map((e) => e.emoji));
    const quick = within(screen.getByRole("group", { name: "Quick reactions" })).getAllByRole("button").slice(0, -1);
    expect(quick).toHaveLength(6);
    expect(quick.map((b) => b.textContent).filter((e) => !known.has(e))).toEqual([]);
  });

  it("opens the whole set from More, with a button for every served category and the emoji used lately", async () => {
    useRecentEmojiStore.setState({ recent: ["🚀"] });
    const { user, onPick } = await openPicker([]);
    await user.click(screen.getByRole("button", { name: "More emoji" }));
    expect(screen.getByRole("searchbox", { name: "Search emoji" })).toHaveFocus();
    const names = within(screen.getByRole("group", { name: "Categories" })).getAllByRole("button").map((b) => b.getAttribute("aria-label")?.toLowerCase());
    expect(names).toEqual(groups.filter((g) => g.key !== "component").map((g) => g.message));
    await user.click(screen.getByRole("button", { name: "🚀" }));
    expect(onPick).toHaveBeenCalledExactlyOnceWith("🚀");
  });

  it("opens the whole set at once where nothing is being reacted to", async () => {
    await openPicker();
    expect(screen.getByRole("group", { name: "Categories" })).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Recent" })).not.toBeInTheDocument();
  });

  it("keeps one row of recent emoji, newest first and each once", () => {
    const { remember } = useRecentEmojiStore.getState();
    for (const emoji of ["1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "5"]) remember(emoji);
    expect(useRecentEmojiStore.getState().recent).toEqual(["5", "10", "9", "8", "7", "6", "4", "3", "2"]);
  });
});
