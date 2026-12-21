// GET/PUT /api/projects/{id}/intake-form: a project's public report form; url is set only while it takes reports.
export interface IntakeForm {
  project_id: string;
  title: string;
  public: boolean;
  url?: string;
}

export const INTAKE_DEFAULT_TITLE = "Report a problem";

export const INTAKE_LEAD =
  "A public form anyone with its address can send: title, description, an optional email and up to three images. Each report lands in the backlog as a ticket labelled intake-form.";

export const INTAKE_SWITCH = "Take reports";

export const INTAKE_ADDRESS_HINT = "Anyone who has it can file a ticket. Turn it off and on for a new one.";

export const INTAKE_TITLE_HINT = "The form's heading, the one thing of yours strangers read.";

export const INTAKE_PROXY_WARNING = {
  title: "Set the trusted proxies first",
  body: "This instance sits behind a proxy whose forwarded addresses it doesn't trust, so every visitor shares one address and the form's limits. Set NEXUL_TRUSTED_PROXIES to its address before you switch it on.",
};
