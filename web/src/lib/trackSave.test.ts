import { act, renderHook } from "@testing-library/react";
import { useForm } from "react-hook-form";
import { expect, it } from "vitest";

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
