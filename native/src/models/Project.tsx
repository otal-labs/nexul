export interface Project {
  id: string;
  name: string;
  /** Immutable 2-5 character uppercase tag (a letter, then letters or digits), unique per workspace, for the human-readable ticket id (PREFIX-N). */
  prefix: string;
}

// A repository attached to a project; the phone reads only its name.
export interface RepoRef {
  owner: string;
  name: string;
  full_name: string;
}

// No pick in this workspace yet (none, or one from another workspace): the first project stands in.
export const effectiveProject = (projects: Project[] | undefined, selectedId: string | null): Project | undefined =>
  projects?.find((p) => p.id === selectedId) ?? projects?.[0];

// GET /api/projects/{id}/mail-address (internal/email/model.go ProjectAddress).
export interface ProjectMailAddress {
  enabled: boolean;
  // Absent while the address is off.
  address?: string;
  // False until an admin sets up inbound mail, without which no address receives anything.
  inbound_on: boolean;
  dropped_last_hour: number;
}
