import type { NotificationKind, SubjectType } from "@nexul/client-core/notifications";

export interface Notification {
  id: string;
  user_id: string;
  workspace_id: string;
  kind: NotificationKind;
  subject_type: SubjectType;
  subject_id: string;
  subject_title: string;
  read: boolean;
  created_at: string;
  /** Where the days a what-shipped digest counted begin; absent on every other kind and on digests from older servers. */
  covers_since?: string;
  /** A doc's folder as it is now; absent for tickets and memories. */
  folder_id?: string;
  folder_name?: string;
  folder_is_default?: boolean;
}

export interface UnreadCount {
  count: number;
  /** Unread per workspace id; a workspace with none is absent. */
  workspaces: Record<string, number>;
}
