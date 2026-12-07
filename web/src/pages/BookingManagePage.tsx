import { useState } from "react";
import { Link, useLocation, useParams } from "react-router";
import { CalendarX, Video } from "lucide-react";

import { errorMessage } from "@/api/client";
import { SignedOutFrame } from "@/components/auth/SignedOutFrame";
import { SignedOutHeader } from "@/components/auth/SignedOutHeader";
import { SlotPicker } from "@/components/booking/SlotPicker";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { Button } from "@/components/ui/button";
import { useCancelBooking, useFetchBookingView, useRescheduleBooking } from "@/hooks/BookingHooks";
import { formatCall, isNotFound, visitorTimezone } from "@/models/Booking";

// A booking's own link, from its email or confirmation: the call, a new time for it, or cancelling it.
export const BookingManagePage = () => {
  const { slug = "", id = "" } = useParams();
  const token = decodeURIComponent(useLocation().hash.slice(1));
  const view = useFetchBookingView(id, token);
  const cancel = useCancelBooking(id, token);
  const reschedule = useRescheduleBooking(id, token);
  const [moving, setMoving] = useState(false);
  const [picked, setPicked] = useState<string>();
  const timeZone = visitorTimezone();
  const broken = !token || isNotFound(view.error);
  const failure = cancel.error ?? reschedule.error;

  const move = () => {
    if (!picked) return;
    reschedule.mutate(picked, { onSuccess: () => { setMoving(false); setPicked(undefined); } });
  };

  return (
    <SignedOutFrame card>
      {broken && <SignedOutHeader title="This link doesn't open a booking" subtitle="Use the link in your confirmation email, all of it." />}
      {!broken && view.isPending && <LoadingDisplay label="Finding your call…" />}
      {!broken && view.error != null && (
        <div className="space-y-3">
          <InlineNotice title="Couldn't load your call">Check your connection and try again.</InlineNotice>
          <Button type="button" variant="outline" className="w-full" onClick={() => void view.refetch()}>
            Try again
          </Button>
        </div>
      )}
      {view.data && (
        <div className="space-y-6">
          <SignedOutHeader
            title={view.data.cancelled ? "This call is cancelled" : `Your call with ${view.data.name}`}
            subtitle={
              <>
                <span className={view.data.cancelled ? "line-through" : "font-medium text-foreground"}>
                  {formatCall(view.data.starts_at, view.data.ends_at, timeZone)}
                </span>{" "}
                ({timeZone.replaceAll("_", " ")})
              </>
            }
          />
          {failure != null && <InlineNotice title="Couldn't change the call">{errorMessage(failure)}</InlineNotice>}
          {view.data.cancelled && (
            <Button asChild size="lg" variant="outline" className="w-full">
              <Link to={`/book/${slug}`}>Book another time</Link>
            </Button>
          )}
          {!view.data.cancelled && !moving && (
            <div className="grid gap-2">
              {view.data.link && (
                <Button asChild size="lg">
                  <a href={view.data.link} target="_blank" rel="noreferrer">
                    <Video aria-hidden />
                    Join link
                  </a>
                </Button>
              )}
              {view.data.slots.length > 0 && (
                <Button type="button" size="lg" variant="outline" onClick={() => setMoving(true)}>
                  Pick another time
                </Button>
              )}
              <div className="flex justify-center pt-1">
                <ConfirmDestroyButton icon={CalendarX} labelled idleLabel="Cancel call" confirmLabel="Yes, cancel it" loading={cancel.isPending} onConfirm={() => cancel.mutate()} />
              </div>
            </div>
          )}
          {!view.data.cancelled && moving && (
            <div className="space-y-5">
              <SlotPicker slots={view.data.slots} timeZone={timeZone} selected={picked ?? view.data.starts_at} onSelect={setPicked} />
              <div className="grid grid-cols-2 gap-2">
                <Button type="button" variant="outline" onClick={() => { setMoving(false); setPicked(undefined); }}>
                  Keep this time
                </Button>
                <Button type="button" disabled={!picked || picked === view.data.starts_at} loading={reschedule.isPending} onClick={move}>
                  Move call
                </Button>
              </div>
            </div>
          )}
        </div>
      )}
    </SignedOutFrame>
  );
};
