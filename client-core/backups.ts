// A bucket is usable once the four things a backup needs are saved; the secret is never read back, only whether it is.
export const backupConfigured = (s: { endpoint: string; bucket: string; access_key_id: string; secret_access_key_set: boolean }): boolean =>
  s.endpoint !== "" && s.bucket !== "" && s.access_key_id !== "" && s.secret_access_key_set;

export type BackupHeadline = "failed" | "on" | "off";

// The newest backup failing outranks the schedule's on or off, so a broken bucket is never shown as fine.
export const backupHeadline = (enabled: boolean, newest: { status: string } | undefined): BackupHeadline => {
  if (newest?.status === "failed") return "failed";
  return enabled ? "on" : "off";
};
