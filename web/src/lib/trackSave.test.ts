import { act, renderHook } from "@testing-library/react";
import { useForm } from "react-hook-form";
import { expect, it } from "vitest";

import { useRecordForm } from "@/hooks/useRecordForm";
import { trackSave } from "@/lib/trackSave";

const opened = () => {
  const { result } = renderHook(() => {
    const form = useForm({ defaultValues: { name: "Acme", path: "docs" } });
    return { form, dirty: form.formState.dirtyFields };
  });
  const type = (name: "name" | "path", value: string) => act(() => result.current.form.setValue(name, value, { shouldDirty: true }));
  return { result, type };
};

it("keeps what was typed while the save was out, and only that is left to save", () => {
  const { result, type } = opened();
  type("name", "Acme Ltd");
  const settle = trackSave(result.current.form);
  type("path", "handbook");

  act(() => settle({ name: "Acme Ltd", path: "docs" }));

  expect(result.current.form.getValues()).toEqual({ name: "Acme Ltd", path: "handbook" });
  expect(result.current.dirty).toEqual({ path: true });
});

it("takes the saved form of a value nobody touched since, such as one the server trimmed", () => {
  const { result, type } = opened();
  type("name", " Acme Ltd ");
  const settle = trackSave(result.current.form);

  act(() => settle({ name: "Acme Ltd", path: "docs" }));

  expect(result.current.form.getValues("name")).toBe("Acme Ltd");
  expect(result.current.dirty).toEqual({});
});

it("takes what someone else changed in another field while the save was out, so Discard returns to that", () => {
  const { result } = renderHook(() => useForm({ defaultValues: { title: "Acme", rows: { web: { name: "" }, admin: { name: "Admin" } } } }));
  const form = result.current;
  act(() => form.setValue("rows.web.name", "Website", { shouldDirty: true }));
  const settle = trackSave(form);
  act(() => form.setValue("rows.admin.name", "Panel"));

  act(() => settle({ title: "Acme", rows: { web: { name: "Website" }, admin: { name: "Admin" } } }));
  act(() => form.reset());

  expect(form.getValues("rows")).toEqual({ web: { name: "Website" }, admin: { name: "Panel" } });
});

it.each([
  ["", false],
  [", though the page's own live update landed before the answer", true],
])("keeps a switch put back while its save was out, as unsaved%s", (_name, updateFirst) => {
  const hook = renderHook(({ values }) => useRecordForm({ values }), { initialProps: { values: { public: false } } });
  const { register, reset, getValues, getFieldState } = hook.result.current;
  const flip = (value: boolean) => act(() => void register("public").onChange({ type: "change", target: { name: "public", value } }));
  flip(true);
  const settle = trackSave(hook.result.current);
  flip(false);
  if (updateFirst) hook.rerender({ values: { public: true } });

  act(() => settle({ public: true }));

  expect([getValues("public"), getFieldState("public").isDirty]).toEqual([false, true]);
  act(() => reset());
  expect(getValues("public")).toBe(true);
});

it("returns to what someone else saved in a field first edited while the save was out", () => {
  const hook = renderHook(({ values }) => useRecordForm({ values }), { initialProps: { values: { title: "Acme", note: "" } } });
  const form = hook.result.current;
  act(() => form.setValue("title", "Acme Ltd", { shouldDirty: true }));
  const settle = trackSave(form);
  hook.rerender({ values: { title: "Acme Ltd", note: "Theirs" } });
  act(() => form.setValue("note", "Theirs and mine", { shouldDirty: true }));

  act(() => settle({ title: "Acme Ltd", note: "" }));

  expect(form.getValues("note")).toBe("Theirs and mine");
  act(() => form.reset());
  expect(form.getValues("note")).toBe("Theirs");
});
