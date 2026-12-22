import { createContext, useContext } from "react";
import type { FieldValues, UseFormReturn } from "react-hook-form";
import { useFormContext } from "react-hook-form";

export interface FormDialogContextValue<TFormValues extends FieldValues = FieldValues> {
  setLoading: (loading: boolean) => void;
  // Disables OK while the form says it can't be sent yet, without the spinner setLoading shows.
  setBlocked: (blocked: boolean) => void;
  // opened is what the dialog started from: an edit sends only what differs from it (sendChanges).
  onSubmit: (handler: (data: TFormValues, opened: TFormValues) => Promise<TFormValues>) => void;
  // "Create more": a form flags via setStayOpen that submit should keep the dialog open, then cleans up itself.
  setStayOpen: (stayOpen: boolean) => void;
  onAfterSubmit: (handler: () => void) => void;
  // Same submit path as the OK button, so a form can wire its own shortcut (e.g. Cmd/Ctrl+Enter).
  submit: () => void;
}

// Context can't be parameterized, so the value is type-erased; useFormDialogContext<T>() restores it.
export const FormDialogContext = createContext<FormDialogContextValue<FieldValues> | null>(null);

export const useFormDialogContext = <TFormValues extends FieldValues>(): UseFormReturn<TFormValues> &
  FormDialogContextValue<TFormValues> => {
  const dialogContext = useContext(FormDialogContext);
  if (dialogContext === null) {
    throw new Error("useFormDialogContext must be used within a FormDialog");
  }
  const rhfMethods = useFormContext<TFormValues>();
  return { ...rhfMethods, ...(dialogContext as FormDialogContextValue<TFormValues>) };
};
