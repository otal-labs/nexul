// An event a handler gave up on, or one automation could not read; GET /api/instance/failed-events lists them newest first.
export interface FailedEvent {
  id: string;
  topic: string;
  payload: unknown;
  // Why part of the payload is left out for this viewer.
  withheld?: string;
  error: string;
  attempts: number;
  created_at: string;
  // Set when one automation skipped it: a replay goes to that automation alone.
  automation_id?: string;
}

export interface FailedEventPage {
  items: FailedEvent[];
  total: number;
}
