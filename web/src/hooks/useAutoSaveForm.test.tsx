import { act, renderHook } from "@testing-library/react";
import { useForm } from "react-hook-form";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { useAutoSaveForm } from "@/hooks/useAutoSaveForm";

interface Values {
  placement: string;
  model: string;
}

const stored: Values = { placement: "in_order", model: "" };

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

// The form over what the server holds, each write answered when the test says so.
const openForm = () => {
  const answers: { land: (values?: Values) => Promise<void>; refuse: () => Promise<void> }[] = [];
  const save = vi.fn(
    (values: Values) =>
      new Promise<Values>((resolve, reject) =>
        answers.push({
          land: (answer = values) => act(async () => resolve(answer)),
          refuse: () => act(async () => reject(new Error("offline"))),
        }),
      ),
  );
  const { result, rerender } = renderHook(
    (props: { stored: Values }) => {
      const form = useForm<Values>({ defaultValues: props.stored });
      useAutoSaveForm(form, props.stored, save);
      return form;
    },
    { initialProps: { stored } },
  );
  const change = async (name: keyof Values, value: string) => {
    act(() => result.current.setValue(name, value));
    await act(() => vi.advanceTimersByTimeAsync(250));
  };
  return { form: result, save, answers, change, changedElsewhere: (next: Values) => rerender({ stored: next }) };
};

const settled = () => act(() => vi.advanceTimersByTimeAsync(250));

it("sends a change made while a write is out only once that write lands, so the last write holds the latest values", async () => {
  const { save, answers, change } = openForm();
  await change("placement", "spread");
  await change("model", "sonnet-5");
  expect(save).toHaveBeenCalledTimes(1);

  await answers[0]!.land();
  expect(save).toHaveBeenCalledTimes(2);
  expect(save).toHaveBeenLastCalledWith({ placement: "spread", model: "sonnet-5" });
});

it("a refused write puts back only what it carried, and a change made meanwhile is still sent", async () => {
  const { form, save, answers, change } = openForm();
  await change("placement", "spread");
  await change("model", "sonnet-5");
  await answers[0]!.refuse();
  expect(form.current.getValues()).toEqual({ placement: "in_order", model: "sonnet-5" });
  expect(save).toHaveBeenLastCalledWith({ placement: "in_order", model: "sonnet-5" });
});

it("a refused write leaves a field alone that was changed again since", async () => {
  const { form, save, answers, change } = openForm();
  await change("placement", "spread");
  await change("placement", "idle_first");
  await answers[0]!.refuse();
  expect(form.current.getValues("placement")).toBe("idle_first");
  expect(save).toHaveBeenLastCalledWith({ ...stored, placement: "idle_first" });
});

it("shows a change saved elsewhere without writing it, and keeps it in the next write", async () => {
  const { form, save, change, changedElsewhere } = openForm();
  changedElsewhere({ ...stored, placement: "spread" });
  await settled();
  expect(form.current.getValues("placement")).toBe("spread");
  expect(save).not.toHaveBeenCalled();

  await change("model", "sonnet-5");
  expect(save).toHaveBeenCalledWith({ placement: "spread", model: "sonnet-5" });
});
