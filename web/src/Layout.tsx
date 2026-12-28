import { Suspense, useMemo, useRef } from "react";
import { Outlet, useLocation } from "react-router";

import { CommandPalette } from "@/components/command/CommandPalette";
import { LazyComputersDialog } from "@/components/computers/LazyComputersDialog";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PhoneBanner } from "@/components/PhoneBanner";
import { DnsTrialBanner } from "@/components/DnsTrialBanner";
import { ServerUpdatedBanner } from "@/components/ServerUpdatedBanner";
import { LicenseNotice } from "@/ee/components/LicenseNotice";
import { ViewAsBanner } from "@/components/ViewAsBanner";
import { Sidebar } from "@/components/sidebar/Sidebar";
import { CallNotesNotice } from "@/components/voice/CallNotesNotice";
import { VoiceCallAudio } from "@/components/voice/VoiceCallAudio";
import { useFetchUnreadCount } from "@/hooks/NotificationHooks";
import { useEnsureWorkspaceSelected } from "@/hooks/WorkspaceHooks";
import { useLiveEvents } from "@/hooks/useLiveEvents";
import { usePageEntrance } from "@/hooks/usePageEntrance";
import { useReportTimezone } from "@/hooks/useReportTimezone";
import { useUnreadTitle } from "@/hooks/useUnreadTitle";
import { liveAddress } from "@/lib/live";
import { useSessionStore } from "@/stores/sessionStore";
import { useSidebarStore } from "@/stores/sidebarStore";
import { useIsViewingAs } from "@/stores/viewAsStore";

export const Layout = () => {
  const collapsed = useSidebarStore((s) => s.collapsed);
  const toggleCollapsed = useSidebarStore((s) => s.toggleCollapsed);
  const isLoggedIn = useSessionStore((s) => s.isLoggedIn);
  const token = useSessionStore((s) => s.token);
  const viewing = useIsViewingAs();
  // The socket authenticates as the signed-in member and cannot carry the view headers, so a view leaves it closed.
  // A new token is a new person: a fresh address reopens the socket as them.
  const address = useMemo(() => (token && !viewing ? liveAddress() : null), [token, viewing]);
  useLiveEvents(address);
  const { data: unread } = useFetchUnreadCount(isLoggedIn);
  useEnsureWorkspaceSelected(isLoggedIn);
  useUnreadTitle(isLoggedIn);
  useReportTimezone(isLoggedIn);
  const { pathname } = useLocation();
  // Wizards own the whole app frame; the sidebar's nav has nothing to point at there.
  const onboarding = /^\/(?:[^/]+\/)?wizard\//.test(pathname);
  // Sign-in, the invitation, setup, an app's sign-in consent, the booking pages and the mail opt-out draw their own full-screen frame, signed in or not.
  const shell = isLoggedIn && !/^\/(?:login|invite|setup|oauth\/authorize|login\/(?:owner|mcp-server|preview\/[^/]+)|unsubscribe|book\/[^/]+(?:\/manage\/[^/]+)?)$/.test(pathname);
  const frame = useRef<HTMLDivElement>(null);
  usePageEntrance(frame);

  // Outside the shell a page paints its own full-screen canvas; inside it, every page floats on the light field.
  return (
    <>
      {!shell && (
        <main className="min-h-screen">
          <Suspense fallback={<LoadingDisplay />}>
            <Outlet />
          </Suspense>
        </main>
      )}
      {shell && (
        // Clipped and positioned, so an escaped absolute child (an sr-only input in a scroller) can't stretch the page.
        <div className="safe-area relative flex h-dvh overflow-clip">
          <div className="light-field" aria-hidden />
          {!onboarding && (
            <Sidebar collapsed={collapsed} onToggleCollapse={toggleCollapsed} unreadCount={unread?.count ?? 0} />
          )}
          {!onboarding && <CommandPalette />}
          {!onboarding && <LazyComputersDialog />}
          <div className="flex min-w-0 flex-1 flex-col">
            <ViewAsBanner />
            <ServerUpdatedBanner />
            {!onboarding && <DnsTrialBanner />}
            <LicenseNotice />
            <PhoneBanner />
            <CallNotesNotice />
            <main className="min-h-0 flex-1 p-2">
              <div ref={frame} className="app-frame">
                <Suspense fallback={<LoadingDisplay />}>
                  <Outlet />
                </Suspense>
              </div>
            </main>
          </div>
        </div>
      )}
      <VoiceCallAudio />
    </>
  );
};
