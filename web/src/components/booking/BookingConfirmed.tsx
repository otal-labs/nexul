import { Link } from "react-router";
import { CalendarCheck, Video } from "lucide-react";

import { SignedOutHeader } from "@/components/auth/SignedOutHeader";
import { CopyButton } from "@/components/settings/CopyButton";
import { Button } from "@/components/ui/button";
import { formatCall, manageLink, type BookingReceipt } from "@/models/Booking";

interface BookingConfirmedProps {
  slug: string;
  name: string;
  receipt: BookingReceipt;
  email: string;
  emailed: boolean;
  timeZone: string;
}

export const BookingConfirmed = ({ slug, name, receipt, email, emailed, timeZone }: BookingConfirmedProps) => (
  <div className="space-y-6">
    <span className="flex size-10 items-center justify-center rounded-lg border border-brand/30 bg-brand/10 text-brand">
      <CalendarCheck className="size-5" aria-hidden />
    </span>
    <SignedOutHeader
      title="You're booked"
      subtitle={
        <>
          Your call with {name} is on <span className="font-medium text-foreground">{formatCall(receipt.starts_at, receipt.ends_at, timeZone)}</span>.
        </>
      }
    />
    <p className="text-sm text-pretty text-muted-foreground">
      {emailed ? `The invite is on its way to ${email}, with a link to change or cancel.` : "Copy the link to change or cancel now: this page won't show it again."}
    </p>
    <div className="grid gap-2">
      {receipt.link && (
        <Button asChild size="lg">
          <a href={receipt.link} target="_blank" rel="noreferrer">
            <Video aria-hidden />
            Join link
          </a>
        </Button>
      )}
      <Button asChild size="lg" variant="outline">
        <Link to={manageLink(slug, receipt.id, receipt.token)}>Change or cancel</Link>
      </Button>
      {!emailed && <CopyButton value={`${window.location.origin}${manageLink(slug, receipt.id, receipt.token)}`} label="Copy link" className="h-10" />}
    </div>
  </div>
);
