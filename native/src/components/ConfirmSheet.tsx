import { useRouter } from "expo-router";
import type { ComponentProps, ReactNode } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";

interface ConfirmSheetProps extends Omit<ComponentProps<typeof ActionButton>, "aria-busy" | "children"> {
  title: string;
  message: string;
  // What the act needs besides a yes, shown between the message and the buttons.
  children?: ReactNode;
  // The act itself: name labels its button, busyLabel replaces it while the server answers.
  mutation: { error: Error | null; isPending: boolean };
  busyLabel: string;
  cancelLabel?: string;
}

// A sheet that asks before it writes. A refusal shows above the buttons and keeps the sheet open.
export const ConfirmSheet = ({ title, message, children, mutation, name, busyLabel, cancelLabel = "Cancel", ...action }: ConfirmSheetProps) => {
  const router = useRouter();
  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title={title} className="px-0 pb-0" />
      <Text className="text-body leading-[22px] text-muted-foreground">{message}</Text>
      {children}
      {mutation.error && <ErrorDisplay error={mutation.error} className="px-0" />}
      <ActionButton {...action} name={name} aria-busy={mutation.isPending}>
        <Text>{mutation.isPending ? busyLabel : name}</Text>
      </ActionButton>
      <Button variant="outline" disabled={mutation.isPending} onPress={() => router.back()}>
        <Text>{cancelLabel}</Text>
      </Button>
    </SheetBody>
  );
};
