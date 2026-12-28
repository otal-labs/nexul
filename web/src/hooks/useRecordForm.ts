import { useCallback } from "react";
import { useForm, type FieldValues, type UseFormProps, type UseFormReturn } from "react-hook-form";

type RecordFormProps<T extends FieldValues, C, O> = Omit<UseFormProps<T, C, O>, "defaultValues" | "resetOptions"> & { values: T };

// A form over a stored record: what its person left alone follows other people's changes, and what they are editing stays.
// The library gives resetOptions to every reset, so one a screen asks for, such as Discard, says that the edits go too.
export const useRecordForm = <T extends FieldValues, C = unknown, O = T>(props: RecordFormProps<T, C, O>): UseFormReturn<T, C, O> => {
  // eslint-disable-next-line no-restricted-syntax -- the one place that sets it
  const form = useForm<T, C, O>({ ...props, resetOptions: { keepDirtyValues: true } } as UseFormProps<T, C, O>);
  const { reset } = form;
  const resetAll = useCallback<typeof reset>((values, options) => reset(values, { keepDirtyValues: false, ...options }), [reset]);
  return { ...form, reset: resetAll };
};
