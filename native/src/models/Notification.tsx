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
}

export interface UnreadCount {
  count: number;
}
