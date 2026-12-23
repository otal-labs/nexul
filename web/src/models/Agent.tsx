import { PLAY_TYPES, type PlayType } from "@/models/Play";

export const AGENT_PATH = "/agent";

// One tab per play type; the tab is the path's one segment and the open row is `?open=`.
export type AgentTab = PlayType;

export const AGENT_TABS: AgentTab[] = ["ticket", "doc", "stack", "interview"];

export const AGENT_TAB_LABELS: Record<AgentTab, string> = {
  ticket: "Ticket plays",
  doc: "Doc plays",
  stack: "Stack plays",
  interview: "Interview plays",
};

export const isAgentTab = (value: string | undefined): value is AgentTab => !!value && (PLAY_TYPES as readonly string[]).includes(value);

// The search param holding the open play or auto play, and the one the Computers dialog reads.
export const OPEN_PARAM = "open";
export const COMPUTERS_PARAM = "computers";
// The open row of a play's new, unsaved auto play.
export const newAutoPlayRow = (playId: string) => `new:${playId}`;

export const agentTabPath = (tab: AgentTab) => `${AGENT_PATH}/${tab}`;

// A play's row, open: what a link to a play points at.
export const agentPlayPath = (tab: AgentTab, id: string) => `${agentTabPath(tab)}?${OPEN_PARAM}=${encodeURIComponent(id)}`;

// Where the Computers dialog opens for a computer, "sessions", "defaults" or "project:<id>".
export const computersDialogPath = (target: string) => `${agentTabPath("ticket")}?${COMPUTERS_PARAM}=${encodeURIComponent(target)}`;

export const DEFAULTS_ID = "defaults";

export const SESSIONS_ID = "sessions";

// With a computer's id, opens that computer's Set up step beside it.
export const SETUP_PARAM = "setup";

export const PROJECT_TARGET_PREFIX = "project:";

export const projectTarget = (projectId: string) => `${PROJECT_TARGET_PREFIX}${projectId}`;

export const computersSearch = (target = "") => `?${COMPUTERS_PARAM}=${encodeURIComponent(target)}`;
