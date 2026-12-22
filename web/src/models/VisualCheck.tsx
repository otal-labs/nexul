export interface VisualImage {
  id: string;
  /** Where the picture is served; its bytes never change. */
  src: string;
  width: number;
  height: number;
}

export interface VisualBaseline {
  id: string;
  picture: VisualImage;
  ticket_id: string;
  approved_by: string;
  approved_at: string;
}

export type VisualState = "new" | "changed" | "same";

export interface VisualShot {
  path: string;
  width: number;
  state: VisualState;
  picture: VisualImage;
  baseline?: VisualBaseline;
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
}

export const pageLines = (text: string): string[] => text.split("\n").map((line) => line.trim()).filter(Boolean);
