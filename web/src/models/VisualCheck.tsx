export interface VisualImage {
  id: string;
  /** Where the picture is served; its bytes never change. */
  src: string;
  width: number;
  height: number;
}

export interface VisualBaseline {
  id: string;
  path: string;
  width: number;
  picture: VisualImage;
  /** Both missing once the ticket it was approved on was deleted or moved to another project. */
  ticket_id?: string;
  ticket_key?: string;
  ticket_merged: boolean;
  approved_by: string;
  approved_at: string;
}

export type VisualState = "new" | "changed" | "same";

export interface VisualShot {
  path: string;
  width: number;
  state: VisualState;
  picture: VisualImage;
  /** Missing when the baseline moved after the picture was compared. */
  changed_pixels?: number;
  deploy_id?: string;
  commit?: string;
  author: string;
  by_agent: boolean;
  created_at: string;
}

export interface VisualCheck {
  pages: string[];
  widths: number[];
  shots: VisualShot[];
  /** The current ones, also of a page and width this ticket has no picture of. */
  baselines: VisualBaseline[];
}

// What a sentence calls the ticket a baseline came from.
export const baselineTicket = ({ ticket_id, ticket_key }: VisualBaseline): string => ticket_key ?? (ticket_id ? "another ticket" : "a ticket no longer in this project");

export const pageLines = (text: string): string[] => text.split("\n").map((line) => line.trim()).filter(Boolean);
