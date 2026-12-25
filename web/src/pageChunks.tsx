import { isValidElement, lazy, type ComponentType, type ReactNode } from "react";
import type { QueryClient } from "@tanstack/react-query";
import { matchRoutes, type RouteObject } from "react-router";

import { whenIdle } from "@/lib/idle";
import type { RouteAccess } from "@/models/Access";
import { loadChannelSettingsDialog, loadPermissionsPanel } from "@/utils/loadAccessDialogs";
import { loadTicketForm } from "@/utils/loadTicketForm";

// Every page is its own chunk: a cold start loads the shell and the page it opens on, the rest once the first screen settles.
const page = <M, C extends ComponentType<Record<string, never>>>(load: () => Promise<M>, pick: (m: M) => C) => {
  let loaded: C | undefined;
  const preload = () => load().then((m) => (loaded = pick(m)));
  // A page already loaded resolves synchronously, so it renders in the same pass instead of behind a fallback React holds for 300ms.
  const resolved = (component: C) => ({ then: (fulfil: (m: { default: C }) => void) => fulfil({ default: component }) });
  const Page = lazy(() => (loaded ? (resolved(loaded) as unknown as Promise<{ default: C }>) : preload().then((component) => ({ default: component }))));
  return Object.assign(Page, { preload, isLoaded: () => loaded !== undefined });
};

interface PageChunk {
  preload: () => Promise<unknown>;
  isLoaded: () => boolean;
}

export const AccessPage = page(() => import("@/pages/AccessPage"), (m) => m.AccessPage);
export const AutomationPage = page(() => import("@/pages/AutomationPage"), (m) => m.AutomationPage);
export const AutomationsPage = page(() => import("@/pages/AutomationsPage"), (m) => m.AutomationsPage);
export const BookingManagePage = page(() => import("@/pages/BookingManagePage"), (m) => m.BookingManagePage);
export const BookingPage = page(() => import("@/pages/BookingPage"), (m) => m.BookingPage);
export const CatalogPage = page(() => import("@/pages/CatalogPage"), (m) => m.CatalogPage);
export const BoardPage = page(() => import("@/pages/BoardPage"), (m) => m.BoardPage);
export const CalendarPage = page(() => import("@/pages/CalendarPage"), (m) => m.CalendarPage);
export const ChatPage = page(() => import("@/pages/ChatPage"), (m) => m.ChatPage);
export const ConfigurationPage = page(() => import("@/pages/ConfigurationPage"), (m) => m.ConfigurationPage);
export const DeployPage = page(() => import("@/pages/DeployPage"), (m) => m.DeployPage);
export const EpisodePage = page(() => import("@/pages/EpisodePage"), (m) => m.EpisodePage);
export const DnsOnboardingPage = page(() => import("@/pages/DnsOnboardingPage"), (m) => m.DnsOnboardingPage);
// The doc beside the docs list, or in the Inbox: a chunk of its own, since the list needs no editor.
export const DocPage = page(() => import("@/pages/DocPage"), (m) => m.DocPage);
export const DocsPage = page(() => import("@/pages/DocsPage"), (m) => m.DocsPage);
export const HomePage = page(() => import("@/pages/HomePage"), (m) => m.HomePage);
export const InboxPage = page(() => import("@/pages/InboxPage"), (m) => m.InboxPage);
export const InterviewPage = page(() => import("@/pages/InterviewPage"), (m) => m.InterviewPage);
export const InvitePreviewPage = page(() => import("@/pages/InvitePreviewPage"), (m) => m.InvitePreviewPage);
export const TranscriptPage = page(() => import("@/pages/TranscriptPage"), (m) => m.TranscriptPage);
export const UnsubscribePage = page(() => import("@/pages/UnsubscribePage"), (m) => m.UnsubscribePage);
export const LoginPage = page(() => import("@/pages/LoginPage"), (m) => m.LoginPage);
export const McpSignInPage = page(() => import("@/pages/McpSignInPage"), (m) => m.McpSignInPage);
export const MemoriesPage = page(() => import("@/pages/MemoriesPage"), (m) => m.MemoriesPage);
export const OwnerLinkPage = page(() => import("@/pages/OwnerLinkPage"), (m) => m.OwnerLinkPage);
export const PreviewSignInPage = page(() => import("@/pages/PreviewSignInPage"), (m) => m.PreviewSignInPage);
export const OAuthAuthorizePage = page(() => import("@/pages/OAuthAuthorizePage"), (m) => m.OAuthAuthorizePage);
export const OwnerWizardPage = page(() => import("@/pages/OwnerWizardPage"), (m) => m.OwnerWizardPage);
export const AgentPage = page(() => import("@/pages/AgentPage"), (m) => m.AgentPage);
export const ProjectSettingsPage = page(() => import("@/pages/ProjectSettingsPage"), (m) => m.ProjectSettingsPage);
export const ProjectWizardImportPage = page(() => import("@/pages/ProjectWizardImportPage"), (m) => m.ProjectWizardImportPage);
export const ProjectWizardNewServicePage = page(() => import("@/pages/ProjectWizardNewServicePage"), (m) => m.ProjectWizardNewServicePage);
export const ProjectWizardTemplatePage = page(() => import("@/pages/ProjectWizardTemplatePage"), (m) => m.ProjectWizardTemplatePage);
export const ProjectWizardPage = page(() => import("@/pages/ProjectWizardPage"), (m) => m.ProjectWizardPage);
export const ReleasesPage = page(() => import("@/pages/ReleasesPage"), (m) => m.ReleasesPage);
export const RunnersPage = page(() => import("@/pages/RunnersPage"), (m) => m.RunnersPage);
export const SetupPage = page(() => import("@/pages/SetupPage"), (m) => m.SetupPage);
export const StackPage = page(() => import("@/pages/StackPage"), (m) => m.StackPage);
export const TicketPage = page(() => import("@/pages/TicketPage"), (m) => m.TicketPage);
export const TopologyPage = page(() => import("@/pages/TopologyPage"), (m) => m.TopologyPage);
export const WelcomeWizardPage = page(() => import("@/pages/WelcomeWizardPage"), (m) => m.WelcomeWizardPage);
export const WorkspaceEntryPage = page(() => import("@/pages/WorkspaceEntryPage"), (m) => m.WorkspaceEntryPage);
export const YourSettingsPage = page(() => import("@/pages/YourSettingsPage"), (m) => m.YourSettingsPage);

// Topology and Interview are left to load on a visit: most sessions never open them, and their chunks are the heaviest.
const warmed: (() => Promise<unknown>)[] = [
  AccessPage.preload,
  AutomationPage.preload,
  AutomationsPage.preload,
  BoardPage.preload,
  CalendarPage.preload,
  ChatPage.preload,
  ConfigurationPage.preload,
  DeployPage.preload,
  EpisodePage.preload,
  DnsOnboardingPage.preload,
  DocPage.preload,
  DocsPage.preload,
  HomePage.preload,
  InboxPage.preload,
  InvitePreviewPage.preload,
  LoginPage.preload,
  MemoriesPage.preload,
  OwnerWizardPage.preload,
  AgentPage.preload,
  ProjectSettingsPage.preload,
  ProjectWizardImportPage.preload,
  ProjectWizardNewServicePage.preload,
  ProjectWizardTemplatePage.preload,
  ProjectWizardPage.preload,
  ReleasesPage.preload,
  RunnersPage.preload,
  CatalogPage.preload,
  SetupPage.preload,
  StackPage.preload,
  TicketPage.preload,
  WorkspaceEntryPage.preload,
  YourSettingsPage.preload,
  loadTicketForm,
  loadPermissionsPanel,
  loadChannelSettingsDialog,
];

const pagesIn = (node: ReactNode): PageChunk[] => {
  if (!isValidElement<{ children?: ReactNode }>(node)) return [];
  const own = node.type as Partial<PageChunk>;
  return [...(own.preload && own.isLoaded ? [own as PageChunk] : []), ...pagesIn(node.props.children)];
};

// Whether every page an element renders has loaded, so it renders without suspending.
export const pagesLoaded = (node: ReactNode) => pagesIn(node).every((chunk) => chunk.isLoaded());

// Settles once every page the element renders has loaded, failed loads included: the route's error screen reports those.
export const loadPages = (node: ReactNode) => Promise.allSettled(pagesIn(node).map((chunk) => chunk.preload()));

// Settles once the pages the URL opens on have loaded; a gated route's page is left to AreaGate, for a viewer it lets in.
export const preloadMatchedPages = (routes: RouteObject[]) =>
  Promise.allSettled(
    (matchRoutes(routes, window.location) ?? [])
      .filter((match) => (match.route.handle as RouteAccess | undefined)?.area === undefined)
      .map((match) => loadPages(match.route.element)),
  );

const SETTLE_POLL_MS = 500;


// Once the first screen's requests have settled, one chunk per idle period, so a first visit to any page doesn't wait on the
// network and warming never competes with the page being opened.
export const warmPagesWhenIdle = (client: QueryClient) => {
  let cancelled = false;
  const queue = [...warmed];
  const next = () => {
    const load = queue.shift();
    if (cancelled || !load) return;
    void load().finally(() => whenIdle(next));
  };
  const start = () => {
    if (cancelled) return;
    if (client.isFetching() > 0) {
      setTimeout(start, SETTLE_POLL_MS);
      return;
    }
    whenIdle(next);
  };
  setTimeout(start, SETTLE_POLL_MS);
  return () => {
    cancelled = true;
  };
};
