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
}

export interface UnreadCount {
  count: number;
}
