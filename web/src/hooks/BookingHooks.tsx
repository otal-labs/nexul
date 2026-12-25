import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import type {
  BookingChallenge,
  BookingPage,
  BookingPagePatch,
  BookingReceipt,
  BookingRequest,
  BookingView,
  PublicBookingPage,
} from "@/models/Booking";
import type { LiveFollower } from "@/lib/live";
import { solveChallenge } from "@/utils/BookingChallengeUtility";

export const getMyBookingPageKey = "getMyBookingPage";
export const getPublicBookingPageKey = "getPublicBookingPage";
export const getBookingViewKey = "getBookingView";

export const useFetchMyBookingPage = () =>
  useQuery({
    queryKey: [getMyBookingPageKey],
    queryFn: async () => (await api.get<BookingPage>("/api/booking-page")).data,
  });

export const bookingFollower: LiveFollower = {
  "calendar.booking_page_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getMyBookingPageKey] }),
};

export const useUpdateBookingPage = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("calendar:write", async (patch: BookingPagePatch) => (await api.patch<BookingPage>("/api/booking-page", patch)).data),
    onSuccess: (page) => {
      client.setQueryData([getMyBookingPageKey], page);
    },
  });
};

// A visitor's view of a page: its free slots and a fresh challenge for the booking form.
export const useFetchPublicBookingPage = (slug: string) =>
  useQuery({
    queryKey: [getPublicBookingPageKey, slug],
    queryFn: async () => (await api.get<PublicBookingPage>(`/api/booking-pages/${encodeURIComponent(slug)}`)).data,
    enabled: !!slug,
    retry: false,
  });

// Solved while the visitor picks a time and types, so sending never waits on it; a new challenge solves again.
export const useSolvedChallenge = (challenge: BookingChallenge | undefined) =>
  useQuery({
    queryKey: ["bookingChallenge", challenge?.token, challenge?.bits],
    queryFn: () => solveChallenge({ token: challenge?.token ?? "", bits: challenge?.bits ?? 0 }),
    enabled: !!challenge,
    staleTime: Infinity,
    gcTime: 0,
  });

export const useBook = (slug: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (body: BookingRequest) =>
      (await api.post<BookingReceipt>(`/api/booking-pages/${encodeURIComponent(slug)}/bookings`, body)).data),
    // Every answer spends the challenge or changes the slots, so the page is read again either way.
    onSettled: () => client.invalidateQueries({ queryKey: [getPublicBookingPageKey, slug] }),
  });
};

export const useFetchBookingView = (id: string, token: string) =>
  useQuery({
    queryKey: [getBookingViewKey, id],
    queryFn: requires("none", async () => (await api.post<BookingView>(`/api/bookings/${id}/view`, { token })).data),
    enabled: !!id && !!token,
    retry: false,
  });

// The saved booking is what the manage link shows next.
const useBookingSaved = (id: string, done: string) => {
  const client = useQueryClient();
  return (view: BookingView) => {
    client.setQueryData([getBookingViewKey, id], view);
    toast.success(done);
  };
};

export const useCancelBooking = (id: string, token: string) =>
  useMutation({
    mutationFn: requires("none", async () => (await api.post<BookingView>(`/api/bookings/${id}/cancel`, { token })).data),
    onSuccess: useBookingSaved(id, "Call cancelled"),
  });

export const useRescheduleBooking = (id: string, token: string) =>
  useMutation({
    mutationFn: requires("none", async (startsAt: string) =>
      (await api.post<BookingView>(`/api/bookings/${id}/reschedule`, { token, starts_at: startsAt })).data),
    onSuccess: useBookingSaved(id, "Call moved"),
  });
