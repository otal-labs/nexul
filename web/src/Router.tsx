import { Suspense, useEffect, useMemo, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Outlet, createBrowserRouter, RouterProvider, type RouteObject } from "react-router";

import { Layout } from "@/Layout";
import { AccessSetupGate } from "@/components/accessgrid/AccessSetupGate";
import { AreaGate } from "@/components/auth/AreaGate";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { OnboardingGate } from "@/components/auth/OnboardingGate";
import { AgentLegacyRedirect } from "@/components/agent/AgentLegacyRedirect";
import { WorkspaceScope } from "@/components/workspace/WorkspaceScope";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { useBootstrapStatus } from "@/hooks/AuthHooks";
import { TabSegmentContext } from "@/hooks/useTabPath";
import { ErrorPage } from "@/pages/ErrorPage";
import {
  AccessPage,
  AgentPage,
  AutomationPage,
  AutomationsPage,
  BoardPage,
  BookingManagePage,
  BookingPage,
  CalendarPage,
  CatalogPage,
  ChatPage,
  ConfigurationPage,
  DeployPage,
  EpisodePage,
  DnsOnboardingPage,
  DocsPage,
  HomePage,
  InboxPage,
  InterviewPage,
  InvitePreviewPage,
  TranscriptPage,
  UnsubscribePage,
  LoginPage,
  McpSignInPage,
  MemoriesPage,
  OAuthAuthorizePage,
  OwnerLinkPage,
  PreviewSignInPage,
  OwnerWizardPage,
  ProjectSettingsPage,
  ProjectWizardImportPage,
  ProjectWizardNewServicePage,
  ProjectWizardTemplatePage,
  ProjectWizardPage,
  ReleasesPage,
  RunnersPage,
  SetupPage,
  StackPage,
  TicketPage,
  TopologyPage,
  WelcomeWizardPage,
  WorkspaceEntryPage,
  YourSettingsPage,
  preloadMatchedPages,
  warmPagesWhenIdle,
} from "@/pageChunks";
import { useSessionStore } from "@/stores/sessionStore";
import type { RouteAccess, RouteArea } from "@/models/Access";

const gate = (area: RouteArea): RouteAccess => ({ area });
const projectGate = (area?: RouteArea): RouteAccess => ({ ...(area && { area }), needsProject: true });

// Each tab is a static route where `:tab` would swallow a sibling's `:id`; the bare path is wrapped alike so tab switches don't remount.
const staticTabs = (path: string, tabs: string[], area: RouteArea, element: ReactNode): RouteObject[] =>
  [undefined, ...tabs].map((tab) => ({
    path: tab ? `${path}/${tab}` : path,
    handle: gate(area),
    element: <TabSegmentContext value={tab}>{element}</TabSegmentContext>,
  }));

// Every page reached from a workspace's sidebar lives under its slug; personal and instance pages stay unprefixed.
const workspaceRoutes: RouteObject[] = [
  { index: true, handle: projectGate(), element: <HomePage /> },
  { path: "inbox/:rowKey?/:tab?", element: <InboxPage /> },
  { path: "calendar", element: <CalendarPage /> },
  { path: "chat", element: <ChatPage /> },
  { path: "chat/:conversationId", element: <ChatPage /> },
  { path: "transcripts/:transcriptId", element: <TranscriptPage /> },
  { path: "wizard/project/import", handle: gate("editStacks"), element: <ProjectWizardImportPage /> },
  { path: "wizard/project/template", handle: gate("editStacks"), element: <ProjectWizardTemplatePage /> },
  { path: "wizard/project/new-service", handle: gate("editStacks"), element: <ProjectWizardNewServicePage /> },
  { path: "wizard/project/:step", handle: gate("wizard"), element: <ProjectWizardPage /> },
  {
    path: "topology",
    handle: gate("topology"),
    element: (
      <Suspense fallback={<LoadingDisplay />}>
        <TopologyPage />
      </Suspense>
    ),
  },
  { path: "docs", handle: projectGate(), element: <DocsPage /> },
  { path: "docs/:projectToken/:docId", handle: projectGate(), element: <DocsPage /> },
  // Mention chips carry only the doc id; the page moves them to the project's URL.
  { path: "docs/:docId", handle: projectGate(), element: <DocsPage /> },
  { path: "memories", handle: projectGate("memories"), element: <MemoriesPage /> },
  { path: "memories/:projectToken/:memoryId", handle: projectGate("memories"), element: <MemoriesPage /> },
  { path: "releases", handle: projectGate("tickets"), element: <ReleasesPage /> },
  { path: "releases/:projectToken/:releaseId", handle: projectGate("tickets"), element: <ReleasesPage /> },
  { path: "board", handle: projectGate("tickets"), element: <BoardPage /> },
  { path: "board/:projectId", handle: projectGate("tickets"), element: <BoardPage /> },
  { path: "tickets/:ticketId/:tab?", handle: projectGate("tickets"), element: <TicketPage /> },
  { path: "runners", element: <RunnersPage /> },
  { path: "agent", element: <AgentPage /> },
  { path: "agent/:tab", element: <AgentPage /> },
  { path: "agent/:kind/:id", element: <AgentLegacyRedirect /> },
  ...staticTabs("automations", ["hosts", "secrets"], "automations", <AutomationsPage />),
  { path: "automations/:id/:tab?", handle: gate("automations"), element: <AutomationPage /> },
  ...staticTabs("access", ["roles", "channels"], "access", <AccessPage />),
  { path: "access/roles/:roleId", handle: gate("access"), element: <TabSegmentContext value="roles"><AccessPage /></TabSegmentContext> },
  { path: "catalog", handle: gate("stacks"), element: <CatalogPage /> },
  { path: "stacks/:stackId", handle: gate("stacks"), element: <StackPage tab="overview" /> },
  { path: "stacks/:stackId/deploys", handle: gate("stacks"), element: <StackPage tab="deploys" /> },
  { path: "stacks/:stackId/database", handle: gate("stacks"), element: <StackPage tab="database" /> },
  { path: "stacks/:stackId/jobs", handle: gate("stacks"), element: <StackPage tab="jobs" /> },
  { path: "stacks/:stackId/vulnerabilities", handle: gate("stacks"), element: <StackPage tab="vulnerabilities" /> },
  { path: "stacks/:stackId/logs/:service?", handle: gate("stacks"), element: <StackPage tab="logs" /> },
  { path: "stacks/:stackId/errors", handle: gate("stacks"), element: <StackPage tab="errors" /> },
  { path: "stacks/:stackId/settings/:section?", handle: gate("stacks"), element: <StackPage tab="settings" /> },
  { path: "stacks/:stackId/deploys/:deployId", handle: gate("deploys"), element: <DeployPage /> },
  // Each of its lines shows only to whoever may open its source, so the server decides, not the stacks area.
  { path: "stacks/:stackId/episodes/:episodeId", element: <EpisodePage /> },
  { path: "configuration/:section?/:tab?", handle: gate("configuration"), element: <ConfigurationPage /> },
  { path: "projects/:projectId/settings/:section?/:tab?", handle: projectGate("projects"), element: <ProjectSettingsPage /> },
  {
    path: "projects/:projectId/interview/:tab?",
    handle: projectGate("memories"),
    element: (
      <Suspense fallback={<LoadingDisplay />}>
        <InterviewPage />
      </Suspense>
    ),
  },
];

// AreaGate loads a gated route's page only once the viewer may open it, so the handle carries the page too.
const withGatedPage = (route: RouteObject): RouteObject =>
  (route.handle as RouteAccess | undefined)?.area === undefined ? route : { ...route, handle: { ...route.handle, page: route.element } };

const buildRoutes = (loggedIn: boolean): RouteObject[] => [
  {
    element: <Layout />,
    // Catches a lazy route's dynamic import throw (deploy while a tab is open) instead of the default error screen.
    // It replaces the Layout, so signed in it supplies the frame the screen expects to fill.
    errorElement: (
      <main className={loggedIn ? "h-dvh p-2" : undefined}>
        <ErrorPage />
      </main>
    ),
    children: [
      { path: "/login", element: <LoginPage /> },
      { path: "/invite", element: <InvitePreviewPage /> },
      { path: "/unsubscribe", element: <UnsubscribePage /> },
      { path: "/oauth/authorize", element: <OAuthAuthorizePage /> },
      { path: "/login/mcp-server", element: <McpSignInPage /> },
      { path: "/login/owner", element: <OwnerLinkPage /> },
      { path: "/login/preview/:containerId", element: <PreviewSignInPage /> },
      // Visitors book without an account, so the booking pages sit beside sign-in, signed in or not.
      { path: "/book/:slug", element: <BookingPage /> },
      { path: "/book/:slug/manage/:id", element: <BookingManagePage /> },
      // The handoff link's landing and re-entry for a wrong GitHub App; the API only accepts either while no user exists.
      { path: "/setup", element: <SetupPage /> },
      ...(loggedIn
        ? [
            { path: "/wizard/onboarding/owner", element: <OwnerWizardPage /> },
            { path: "/wizard/welcome", element: <WelcomeWizardPage /> },
            {
              element: (
                <OnboardingGate>
                  <Outlet />
                </OnboardingGate>
              ),
              children: [
                { path: "/", element: <WorkspaceEntryPage /> },
                { path: "/wizard/onboarding/dns", element: <DnsOnboardingPage /> },
                { path: "/settings/:section?/:tab?", element: <YourSettingsPage /> },
                {
                  path: "/:workspace",
                  element: <WorkspaceScope />,
                  children: [
                    {
                      element: (
                        <ProjectRevokedGate>
                          <AccessSetupGate>
                            <AreaGate>
                              <Outlet />
                            </AreaGate>
                          </AccessSetupGate>
                        </ProjectRevokedGate>
                      ),
                      children: workspaceRoutes.map(withGatedPage),
                    },
                  ],
                },
              ],
            },
          ]
        : [{ path: "/", element: <HomePage /> }]),
      { path: "*", element: <ErrorPage /> },
    ],
  },
];

export const AppRouter = () => {
  const loggedIn = useSessionStore((s) => s.isLoggedIn);
  const client = useQueryClient();
  const routes = useMemo(() => buildRoutes(loggedIn), [loggedIn]);
  const router = useMemo(() => createBrowserRouter(routes), [routes]);
  // The page the URL opens on loads alongside the bootstrap request, and the router waits for it, so the page renders in
  // the same pass as the shell instead of behind a fallback React holds for 300ms. A gated page waits in AreaGate instead.
  const [pageLoaded, setPageLoaded] = useState(false);
  useEffect(() => {
    void preloadMatchedPages(routes).then(() => setPageLoaded(true));
  }, [routes]);
  // Signed out, the next page load is the sign-in redirect, so only a session warms the other pages.
  useEffect(() => (loggedIn ? warmPagesWhenIdle(client) : undefined), [client, loggedIn]);

  // Rendered here, not as a route: once bootstrap-status reports configured, no URL can reach this page again.
  const { data: bootstrapStatus, isPending } = useBootstrapStatus();
  const needsBootstrap = bootstrapStatus !== undefined && !bootstrapStatus.configured;

  // key: remount RouterProvider on the auth flip, or the old router's stale subscription desyncs UI state.
  const routerReady = !isPending && pageLoaded;
  return (
    <>
      {!routerReady && !needsBootstrap && <LoadingDisplay />}
      {needsBootstrap && (
        <Suspense fallback={<LoadingDisplay />}>
          <SetupPage />
        </Suspense>
      )}
      {routerReady && !needsBootstrap && <RouterProvider key={loggedIn ? "in" : "out"} router={router} />}
    </>
  );
};
