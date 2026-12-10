// Whether ended play runs go to the log store as traces, with what the exporter did since the server started.
export interface PlayTraces {
  enabled: boolean;
  // False when the instance has no log store, so there is nowhere to send them.
  available: boolean;
  sent: number;
  dropped: { queue_full: number; unreachable: number; switched_off: number };
}
