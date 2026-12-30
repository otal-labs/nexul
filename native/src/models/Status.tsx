import type { StatusKind } from "@nexul/client-core/boardStage";

// A project's status column; the server already returns these ordered by kind then position (the board's column order).
export interface BoardStatus {
  id: string;
  name: string;
  position: number;
  kind: StatusKind;
}
