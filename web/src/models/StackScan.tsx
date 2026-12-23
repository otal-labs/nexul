import { z } from "zod";

import { countLabel } from "@/utils/CountUtility";

// A scan of a stack's images for known vulnerabilities (ADR 0545), as the server's deploy domain answers it.
export const SEVERITIES = ["critical", "high", "medium", "low", "negligible", "unknown"] as const;
export type Severity = (typeof SEVERITIES)[number];

export interface StackFinding {
  finding_id: string;
  image: string;
  id: string;
  package: string;
  kind?: string;
  installed: string;
  fixed?: string;
  severity: Severity;
  url?: string;
  first_seen_at: string;
  accepted?: { reason: string; user_id: string; login?: string; at: string };
}

export interface ScannedImage {
  image: string;
  ref: string;
  containers: string[];
  os?: string;
  error?: string;
  // The scan had no time left for it; the next one starts with it.
  not_reached?: boolean;
}

export interface StackScan {
  enabled: boolean;
  running: boolean;
  // Due, and behind the scan of another stack on the same machine.
  waiting?: boolean;
  blocked?: string;
  scanned_at?: string;
  ended_at?: string;
  error?: string;
  list_built_at?: string;
  list_note?: string;
  images: ScannedImage[];
  open: Partial<Record<Severity, number>>;
  fixable: Partial<Record<Severity, number>>;
  accepted: number;
  left_out?: number;
  findings: { items: StackFinding[]; total: number; next_offset?: number };
}

export interface ImageScans {
  enabled: boolean;
}

// A container that could not be looked at may run an image nobody knows; it goes by its own name.
export const imageTitle = (image: ScannedImage): string => image.ref || image.containers.join(", ");

export const totalOf = (counts: StackScan["open"]): number => SEVERITIES.reduce((sum, s) => sum + (counts[s] ?? 0), 0);

// "2 critical, 14 high, 31 medium": the severities a stack has, the worst first.
export const severityWords = (counts: StackScan["open"]): string =>
  SEVERITIES.filter((s) => counts[s]).map((s) => `${counts[s]} ${s}`).join(", ");

export const openWords = (scan: StackScan): string => {
  const open = totalOf(scan.open);
  if (open === 0) return scan.accepted > 0 ? "None left that nobody accepted." : "None found.";
  return `${severityWords(scan.open)}. ${countLabel(totalOf(scan.fixable), "has", "have")} a fix.`;
};

export const ACCEPT_REASON_MAX = 500;

export const AcceptFindingFormSchema = z.object({
  reason: z.string().trim().min(1, "Say why the stack can live with it.").max(ACCEPT_REASON_MAX),
});

export type AcceptFindingFormData = z.infer<typeof AcceptFindingFormSchema>;
