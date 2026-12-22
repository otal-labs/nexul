// GET /api/projects/{id}/mail-address (internal/email/model.go ProjectAddress).
export interface ProjectMailAddress {
  enabled: boolean;
  // Absent while the address is off.
  address?: string;
  // False until an admin sets up inbound mail, without which no address receives anything.
  inbound_on: boolean;
  // Mail a cap dropped in the hour since the first such drop.
  dropped_last_hour: number;
}
