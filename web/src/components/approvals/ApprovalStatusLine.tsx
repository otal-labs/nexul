import { expiredDetail, type Approval, type ApprovalStatus } from "@nexul/client-core/approval";

import { SettingsStatus, type SettingsStatusTone } from "@/components/settings/SettingsStatus";
import { inSentence } from "@/models/Schedule";
import { formatAheadTime, formatRelativeTime } from "@/utils/TimeUtility";

const states: Record<ApprovalStatus, { tone: SettingsStatusTone; label: string }> = {
  pending: { tone: "warning", label: "Waiting for you" },
  approved: { tone: "success", label: "Approved" },
  used: { tone: "success", label: "Ran" },
  denied: { tone: "destructive", label: "Denied" },
  expired: { tone: "muted", label: "Expired" },
};

const detail = (a: Approval): string => {
  if (a.status === "pending") return `did not run yet · expires ${inSentence(formatAheadTime(a.expires_at))}`;
  if (a.status === "approved") return "runs once when the agent calls it again";
  if (a.status === "used" && a.used_at) return `once, ${formatRelativeTime(a.used_at)}`;
  if (a.status === "denied") return a.reason ? `did not run · ${a.reason}` : "did not run";
  return expiredDetail(a);
};

// Where an approval stands, as a status dot beside plain text, with what that meant for the call.
export const ApprovalStatusLine = ({ approval }: { approval: Approval }) => (
  <SettingsStatus tone={states[approval.status].tone} detail={detail(approval)}>
    {states[approval.status].label}
  </SettingsStatus>
);
