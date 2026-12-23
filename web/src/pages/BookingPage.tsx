import { useState } from "react";
import { useParams } from "react-router";
import { ChevronLeft } from "lucide-react";

import { SignedOutFrame } from "@/components/auth/SignedOutFrame";
import { SignedOutHeader } from "@/components/auth/SignedOutHeader";
import { BookingConfirmed } from "@/components/booking/BookingConfirmed";
import { BookingForm } from "@/components/booking/BookingForm";
import { SlotPicker } from "@/components/booking/SlotPicker";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Button } from "@/components/ui/button";
import { useFetchPublicBookingPage } from "@/hooks/BookingHooks";
import { formatDay, formatTime, isNotFound, minutesLabel, visitorTimezone, type BookingReceipt } from "@/models/Booking";

// A member's public booking page: no sign-in, a free time, who is booking, then the confirmation.
export const BookingPage = () => {
  const { slug = "" } = useParams();
  const page = useFetchPublicBookingPage(slug);
  const [slot, setSlot] = useState<string>();
  const [booked, setBooked] = useState<{ receipt: BookingReceipt; email: string }>();
  const timeZone = visitorTimezone();
  const missing = isNotFound(page.error);

  return (
    <SignedOutFrame card>
      {page.isPending && <LoadingDisplay label="Finding free times…" />}
      {missing && !booked && (
        <SignedOutHeader title="This booking page isn't open" subtitle="Its address may have changed, or it's taking no bookings for now." />
      )}
      {page.error != null && !missing && (
        <div className="space-y-3">
          <InlineNotice title="Couldn't load the free times">Check your connection and try again.</InlineNotice>
          <Button type="button" variant="outline" className="w-full" onClick={() => void page.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {page.data && booked && (
        <BookingConfirmed slug={slug} name={page.data.name} receipt={booked.receipt} email={booked.email} emailed={page.data.email_invites} timeZone={timeZone} />
      )}
      {page.data && !booked && !missing && (
        <div className="space-y-6">
          <SignedOutHeader
            title={`Book a call with ${page.data.name}`}
            subtitle={`${minutesLabel(page.data.duration_minutes)}, by video. Times are in ${timeZone.replaceAll("_", " ")}.`}
          />
          {!slot && <SlotPicker slots={page.data.slots} timeZone={timeZone} onSelect={setSlot} />}
          {slot && (
            <>
              <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-muted/40 px-3 py-2.5">
                <p className="min-w-0 text-sm">
                  <span className="block font-medium text-foreground">{formatDay(slot, timeZone)}</span>
                  <span className="block text-muted-foreground tabular-nums">
                    {formatTime(slot, timeZone)} to {formatTime(new Date(Date.parse(slot) + page.data.duration_minutes * 60_000).toISOString(), timeZone)}
                  </span>
                </p>
                <Button type="button" variant="ghost" size="sm" onClick={() => setSlot(undefined)}>
                  <ChevronLeft aria-hidden />
                  Change
                </Button>
              </div>
              <BookingForm page={page.data} slot={slot} timeZone={timeZone} onBooked={(receipt, email) => setBooked({ receipt, email })} />
            </>
          )}
        </div>
      )}
    </SignedOutFrame>
  );
};
