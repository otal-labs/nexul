import { act, renderHook } from "@testing-library/react";
import { expect, it } from "vitest";

import { useDraftText } from "@/hooks/useDraftText";

const edit = (stored: string) => renderHook((props: { stored: string }) => useDraftText(props.stored), { initialProps: { stored } });

it("follows the stored text until someone types, then keeps what they typed whatever is saved meanwhile", () => {
  const { result, rerender } = edit("old");
  rerender({ stored: "renamed" });
  expect(result.current).toMatchObject({ text: "renamed", dirty: false });

  act(() => result.current.setText("mine"));
  rerender({ stored: "renamed again" });
  expect(result.current).toMatchObject({ text: "mine", dirty: true });

  act(() => result.current.discard());
  expect(result.current).toMatchObject({ text: "renamed again", dirty: false });
});

it("shows the saved text until the stored value has caught up, then follows the stored one again", () => {
  const { result, rerender } = edit("old");
  act(() => result.current.setText("mine"));
  act(() => result.current.settle("mine"));
  expect(result.current.text).toBe("mine");

  rerender({ stored: "mine" });
  expect(result.current).toMatchObject({ text: "mine", dirty: false });
  rerender({ stored: "old" });
  expect(result.current).toMatchObject({ text: "old", dirty: false });
});

it("keeps what was typed after the save left", () => {
  const { result, rerender } = edit("old");
  act(() => result.current.setText("mine"));
  act(() => result.current.setText("mine, longer"));
  act(() => result.current.settle("mine"));
  rerender({ stored: "mine" });
  expect(result.current).toMatchObject({ text: "mine, longer", dirty: true });
});

it("says when someone else saved under the typing, and never for this person's own save", () => {
  const { result, rerender } = edit("old");
  act(() => result.current.setText("mine"));
  act(() => result.current.setText("mine, longer"));
  act(() => result.current.settle("mine"));
  expect(result.current.behind).toBe(false);
  rerender({ stored: "mine" });
  expect(result.current.behind).toBe(false);

  rerender({ stored: "theirs" });
  expect(result.current).toMatchObject({ text: "mine, longer", behind: true });
  act(() => result.current.discard());
  expect(result.current).toMatchObject({ text: "theirs", behind: false });
});
