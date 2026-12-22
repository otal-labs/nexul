import { Controller, useForm } from "react-hook-form";

import { ColorPicker } from "@/components/settings/ColorPicker";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useRenameCategory } from "@/hooks/CategoryHooks";
import type { Category } from "@/models/Category";

interface CategoryEditFormProps {
  category: Category;
  onDone: () => void;
}

interface CategoryEditValues {
  name: string;
  color: string;
  starts_on: string;
  ends_on: string;
}

// The rename endpoint is full-replacement, so every save carries the color from the form, changed or not; the days go only when they changed.
export const CategoryEditForm = ({ category, onDone }: CategoryEditFormProps) => {
  const renameCategory = useRenameCategory();
  const form = useForm<CategoryEditValues>({
    values: { name: category.name, color: category.color, starts_on: category.starts_on, ends_on: category.ends_on },
    resetOptions: { keepDirtyValues: true },
  });

  const save = form.handleSubmit(async ({ name, color, starts_on, ends_on }) => {
    const trimmed = name.trim();
    const daysChanged = starts_on !== category.starts_on || ends_on !== category.ends_on;
    if (trimmed && (trimmed !== category.name || color !== category.color || daysChanged)) {
      await renameCategory.mutateAsync({ id: category.id, name: trimmed, color, ...(daysChanged ? { starts_on, ends_on } : {}) });
    }
    onDone();
  });

  return (
    <form onSubmit={(event) => void save(event)} className="settle-in flex flex-col gap-2 px-3 py-2.5">
      <Controller
        control={form.control}
        name="name"
        render={({ field }) => (
          <Input
            aria-label="Category name"
            autoFocus
            {...field}
            onKeyDown={(event) => {
              if (event.key === "Escape") onDone();
            }}
          />
        )}
      />
      {/* Both days make the category a cycle; clearing both turns it back into a plain category. */}
      <fieldset className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <legend className="sr-only">Cycle dates</legend>
        <span>Cycle</span>
        <Controller
          control={form.control}
          name="starts_on"
          render={({ field }) => <Input type="date" aria-label="Cycle start" className="h-8 w-auto text-xs" {...field} />}
        />
        <span aria-hidden>to</span>
        <Controller
          control={form.control}
          name="ends_on"
          render={({ field }) => <Input type="date" aria-label="Cycle end" className="h-8 w-auto text-xs" {...field} />}
        />
      </fieldset>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Controller
          control={form.control}
          name="color"
          render={({ field }) => <ColorPicker label="Category color" value={field.value} onChange={field.onChange} />}
        />
        <div className="flex gap-1">
          <Button type="button" variant="ghost" size="sm" onClick={onDone}>
            Cancel
          </Button>
          <Button type="submit" size="sm" loading={renameCategory.isPending}>
            Save
          </Button>
        </div>
      </div>
    </form>
  );
};
