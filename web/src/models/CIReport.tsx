// A project's CI test reports switch (ADR 0280); token comes only in the answer that turned them on.
export interface ProjectCIReports {
  enabled: boolean;
  created_at?: string;
  token?: string;
}
