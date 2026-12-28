import { act, renderHook } from "@testing-library/react";
import { expect, it } from "vitest";

import { useRecordForm } from "@/hooks/useRecordForm";

const saved = { name: "Acme", path: "docs" };
const opened = () => {
  const hook = renderHook(
    ({ values }) => {
      const form = useRecordForm({ values });
      return { form, isDirty: form.formState.isDirty };
    },
    { initialProps: { values: saved } },
  );
  const type = (name: "name" | "path", value: string) => act(() => hook.result.current.form.setValue(name, value, { shouldDirty: true }));
  return { ...hook, type };
};

it("keeps the field being edited through someone else's save, and follows it in the others", () => {
  const { result, rerender, type } = opened();
  type("name", "Acme Ltd");

  rerender({ values: { name: "Acme Inc", path: "handbook" } });

  expect(result.current.form.getValues()).toEqual({ name: "Acme Ltd", path: "handbook" });
});

it("drops the edits when a reset is asked for", () => {
  const { result, type } = opened();
  type("name", "Acme Ltd");

  act(() => result.current.form.reset());

  expect(result.current.form.getValues()).toEqual(saved);
  expect(result.current.isDirty).toBe(false);
});
