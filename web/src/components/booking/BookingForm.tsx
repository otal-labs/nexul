import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { z } from "zod";

import { errorMessage } from "@/api/client";
import { FormInput } from "@/components/FormInput";
import { InlineNotice } from "@/components/InlineNotice";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { useBook, useSolvedChallenge } from "@/hooks/BookingHooks";
import type { BookingReceipt, PublicBookingPage } from "@/models/Booking";

const BookingFormSchema = z.object({
  name: z.string().trim().min(1, "Your name is required").max(100, "At most 100 characters"),
  company: z.string().trim().max(100, "At most 100 characters"),
  email: z.string().trim().email("An email address such as alice@example.com"),
  note: z.string().trim().max(1000, "At most 1000 characters"),
  website: z.string(),
});

type BookingFormData = z.infer<typeof BookingFormSchema>;

interface BookingFormProps {
  page: PublicBookingPage;
  slot: string;
  timeZone: string;
  onBooked: (receipt: BookingReceipt, email: string) => void;
}

// Who is booking; the challenge solves while they type, so Book waits on it only when they are quicker than a second.
export const BookingForm = ({ page, slot, timeZone, onBooked }: BookingFormProps) => {
  const book = useBook(page.slug);
  const solved = useSolvedChallenge(page.challenge);
  const form = useForm<BookingFormData>({
    defaultValues: { name: "", company: "", email: "", note: "", website: "" },
    resolver: zodResolver(BookingFormSchema),
  });

  const submit = form.handleSubmit(async (data) => {
    if (!solved.data) return;
    // A refusal shows under the form from the mutation's own error.
    const receipt = await book
      .mutateAsync({ ...data, starts_at: slot, timezone: timeZone, challenge: page.challenge.token, nonce: solved.data })
      .catch(() => undefined);
    if (receipt) onBooked(receipt, data.email);
  });

  return (
    <form className="space-y-4" onSubmit={(e) => void submit(e)} noValidate>
      <FormInput control={form.control} name="name" label="Name" autoComplete="name" />
      <FormInput control={form.control} name="company" label="Company" autoComplete="organization" placeholder="Optional" />
      <FormInput control={form.control} name="email" label="Email" type="email" autoComplete="email" inputMode="email" />
      <div className="space-y-2">
        <label htmlFor="booking-note" className="text-sm font-medium">
          What would you like to talk about?
        </label>
        <Textarea id="booking-note" rows={3} maxLength={1000} placeholder="Optional" {...form.register("note")} />
      </div>
      {/* People never see this field; a script filling every input does, and its booking is refused. */}
      <div aria-hidden className="absolute -left-[9999px] size-px overflow-hidden">
        <label htmlFor="booking-website">Website</label>
        <input id="booking-website" tabIndex={-1} autoComplete="off" {...form.register("website")} />
      </div>
      {book.error != null && <InlineNotice title="Couldn't book this time">{errorMessage(book.error)}</InlineNotice>}
      <Button type="submit" size="lg" className="w-full" disabled={!solved.data || form.formState.isSubmitting}>
        {(!solved.data || form.formState.isSubmitting) && <Spinner />}
        {form.formState.isSubmitting ? "Booking…" : "Book call"}
      </Button>
    </form>
  );
};
