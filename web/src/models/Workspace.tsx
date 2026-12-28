import { z } from "zod";

import type { RouteArea } from "@/models/Access";

// Mirrors internal/tenancy/model.go's Workspace wire shape (ticket 07).
export interface Workspace {
  id: string;
  name: string;
  // Names the workspace in every URL: /<slug>/board. Kept through a rename unless changed on purpose.
  slug: string;
  // A free-text template with {ticket.Field} placeholders; any member reads it, only workspaces:write can change it.
  mention_chip_template: string;
  // False while the workspace follows the instance's chip template; mention_chip_template is always the resolved text.
  mention_chip_template_edited: boolean;
  created_at: string;
  updated_at: string;
  // Set only on the archived workspaces the instance Owner lists.
  archived_at?: string;
}

// The one workspace every install seeds (tenancy.DefaultWorkspaceID), whose Owner is the instance Owner and which can't be archived.
export const INSTANCE_WORKSPACE_ID = "workspace-default";

export const SaveWorkspaceFormSchema = z.object({
  name: z.string().trim().min(1, "Workspace name is required"),
});

export type SaveWorkspaceFormData = z.infer<typeof SaveWorkspaceFormSchema>;

export const MAX_SLUG_LENGTH = 48;

// Same rule as internal/tenancy's Slugify, so a name previews the slug the server derives from it.
export const slugify = (name: string): string =>
  name
    .replace(/[A-Z]+/g, (letters) => letters.toLowerCase())
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, MAX_SLUG_LENGTH)
    .replace(/-+$/, "") || "workspace";

// The top-level paths the server and this app own; mirrors internal/tenancy's reservedSlugs, which the server enforces.
export const RESERVED_SLUGS: ReadonlySet<string> = new Set([
  "api", "assets", "auth", "book", "hooks", "invite", "login", "logout", "mcp", "oauth", "onboarding", "openobserve", "pub",
  "settings", "setup", "static", "swagger", "unsubscribe", "wizard", "ws",
]);

// The slug the server would give a new workspace of this name, before it looks for one already taken.
export const slugForName = (name: string): string => {
  const slug = slugify(name);
  return RESERVED_SLUGS.has(slug) ? `${slug}-2` : slug;
};

// Keeps what a person types in the URL field a slug in the making: lowercase, dashes for anything else, no doubled
// or leading dash. A trailing dash stays so "my-app" can be typed; the schema refuses it until a letter follows.
export const normalizeSlugInput = (value: string): string =>
  value
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+/, "");

// current is the address it has already: one reserved since stays its own, as the server lets it.
export const workspaceGeneralFormSchema = (current: string) => z.object({
  name: z.string().trim().min(1, "Workspace name is required"),
  slug: z
    .string()
    .min(1, "URL is required")
    .max(MAX_SLUG_LENGTH, `URL can be at most ${MAX_SLUG_LENGTH} characters`)
    .regex(/^[a-z0-9]+(-[a-z0-9]+)*$/, "Use lowercase letters and digits, joined by single dashes")
    .refine((slug) => slug === current || !RESERVED_SLUGS.has(slug), "That address is used by the app itself"),
});

export type WorkspaceGeneralFormData = z.infer<ReturnType<typeof workspaceGeneralFormSchema>>;

// The workspace.updated frame: the workspace's new name and slug.
export interface WorkspaceUpdate {
  workspace_id: string;
  name: string;
  slug: string;
}

// The workspace.archived and workspace.restored frames: who was in it, since an archived workspace resolves no one.
export interface WorkspaceArchiveFrame extends WorkspaceUpdate {
  user_ids: string[];
}

// The same page under a workspace's new slug, or undefined when the path isn't inside that workspace.
export const replaceWorkspaceSlug = (pathname: string, from: string, to: string): string | undefined => {
  if (pathname === `/${from}`) return `/${to}`;
  if (pathname.startsWith(`/${from}/`)) return `/${to}${pathname.slice(from.length + 1)}`;
  return undefined;
};

// The workspace slug a path opens in, or "" on the app's own top-level pages ("/", "/settings", "/oauth/authorize").
export const pathWorkspaceSlug = (pathname: string): string => {
  const segment = pathname.split("/")[1] ?? "";
  return RESERVED_SLUGS.has(segment) ? "" : segment;
};

// Prefixes a workspace-relative path ("/board", "/tickets/WEB-1") with the workspace's slug.
export const workspacePath = (slug: string, path: string): string => `/${slug}${path === "/" ? "" : path}`;

// What the viewer may open in the workspace being switched to.
export interface WorkspaceAccess {
  canOpen: (area: RouteArea) => boolean;
  // Its Configuration sections the viewer may open, in nav order.
  configurationSections: readonly string[];
}

// Section → the area a switch needs, and where it lands: items are workspace-bound, so only the section survives.
const sectionLandings: Record<string, { area?: RouteArea; path: string }> = {
  board: { area: "tickets", path: "/board" },
  tickets: { area: "tickets", path: "/board" },
  projects: { area: "tickets", path: "/board" },
  docs: { area: "docs", path: "/docs" },
  memories: { area: "memories", path: "/memories" },
  chat: { path: "/chat" },
  inbox: { path: "/inbox" },
  runners: { path: "/runners" },
  topology: { area: "topology", path: "/topology" },
  stacks: { area: "topology", path: "/topology" },
  agent: { path: "/agent" },
  automations: { area: "automations", path: "/automations" },
  calendar: { path: "/calendar" },
  releases: { area: "tickets", path: "/releases" },
  catalog: { area: "stacks", path: "/catalog" },
  access: { area: "access", path: "/access" },
  wizard: { area: "wizard", path: "/wizard/project/project" },
};

const configurationLanding = (section: string | undefined, access: WorkspaceAccess): string | undefined => {
  if (section && access.configurationSections.includes(section)) return `/configuration/${section}`;
  const first = access.configurationSections.find((s) => s !== "danger");
  return first && `/configuration/${first}`;
};

// Where the workspace switcher lands: the same section in the target workspace, never the item (a project, doc,
// ticket, or conversation belongs to the workspace it was opened in); home when the viewer can't open it there.
export const switchWorkspacePath = (pathname: string, targetSlug: string, access: WorkspaceAccess): string => {
  const [section, next] = pathname.split("/").filter(Boolean).slice(1);
  const home = workspacePath(targetSlug, "/");
  if (section === "configuration") {
    const landing = configurationLanding(next, access);
    return landing ? workspacePath(targetSlug, landing) : home;
  }
  const landing = section ? sectionLandings[section] : undefined;
  if (!landing || (landing.area && !access.canOpen(landing.area))) return home;
  return workspacePath(targetSlug, landing.path);
};
