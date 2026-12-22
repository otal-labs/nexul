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

it("lets go of the typed text once it is saved, but not of what was typed after the save left", () => {
  const { result, rerender } = edit("old");
  act(() => result.current.setText("mine"));
  act(() => result.current.setText("mine, longer"));
  act(() => result.current.onSaved("mine"));
  expect(result.current.text).toBe("mine, longer");

  act(() => result.current.onSaved("mine, longer"));
  rerender({ stored: "mine, longer" });
  rerender({ stored: "theirs" });
  expect(result.current).toMatchObject({ text: "theirs", dirty: false });
});
