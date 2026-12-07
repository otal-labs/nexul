import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { BookingAvailabilityCard } from "@/components/you/BookingAvailabilityCard";
import { BookingPageCard } from "@/components/you/BookingPageCard";
import { useFetchMyBookingPage } from "@/hooks/BookingHooks";

export const BookingPageSection = () => {
  const { data, isPending, error } = useFetchMyBookingPage();

  return (
    <>
      {isPending && (
        <SettingsCard id="booking-page" title="Booking page">
          <LoadingDisplay />
        </SettingsCard>
      )}
      {error && (
        <SettingsCard id="booking-page" title="Booking page">
          <ErrorDisplay error={error} />
        </SettingsCard>
      )}
      {data && <BookingPageCard page={data} />}
      {data && <BookingAvailabilityCard page={data} />}
    </>
  );
};
