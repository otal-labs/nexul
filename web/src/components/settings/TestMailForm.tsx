import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { useSendTestMail } from "@/hooks/EmailHooks";
import type { MailAddressFormData } from "@/models/Email";

export const TestMailForm = () => {
  const { control, onSubmit } = useFormDialogContext<MailAddressFormData>();
  const send = useSendTestMail();

  onSubmit(async (input) => {
    await send.mutateAsync(input.to);
    return input;
  });

  return <FormInput control={control} name="to" id="test-mail-to" label="Send to" type="email" placeholder="alice@example.com" autoFocus />;
};
