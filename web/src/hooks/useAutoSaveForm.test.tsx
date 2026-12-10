import { act, renderHook } from "@testing-library/react";
import { useForm } from "react-hook-form";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { useAutoSaveForm } from "@/hooks/useAutoSaveForm";

interface Values {
  placement: string;
  model: string;
}

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

it("sends a change made while a write is out only once that write lands, so the last write holds the latest values", async () => {
  const landings: (() => void)[] = [];
  const save = vi.fn((values: Values) => new Promise<Values>((resolve) => landings.push(() => resolve(values))));
  const { result } = renderHook(() => {
    const form = useForm<Values>({ defaultValues: { placement: "in_order", model: "" } });
    useAutoSaveForm(form, save);
    return form;
  });

  act(() => result.current.setValue("placement", "spread"));
  await act(() => vi.advanceTimersByTimeAsync(250));
  act(() => result.current.setValue("model", "sonnet-5"));
  await act(() => vi.advanceTimersByTimeAsync(250));
  expect(save).toHaveBeenCalledTimes(1);

  await act(async () => landings[0]!());
  expect(save).toHaveBeenCalledTimes(2);
  expect(save).toHaveBeenLastCalledWith({ placement: "spread", model: "sonnet-5" });
});
