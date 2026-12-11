// Whether integration webhooks and notification destinations may post to a private network or this host (ADR 0306).
export interface PrivateNetworkTargets {
  enabled: boolean;
  // Turned on by the upgrade for integration webhooks that already posted there; destinations stay public until the Owner sets it.
  by_upgrade: boolean;
}
