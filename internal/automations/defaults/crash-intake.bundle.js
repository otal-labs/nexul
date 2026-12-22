// sdk/src/define-automation.ts
class Automation {
  name;
  description;
  configSchema;
  handlers = new Map;
  constructor(opts) {
    if (!opts.name.trim())
      throw new Error("defineAutomation requires a non-empty name");
    this.name = opts.name;
    this.description = opts.description;
    this.configSchema = opts.config ?? {};
  }
  on(topic, handler) {
    this.handlers.set(topic, handler);
    return this;
  }
  getHandler(topic) {
    return this.handlers.get(topic);
  }
  get subscriptions() {
    return [...this.handlers.keys()];
  }
}
function defineAutomation(opts) {
  return new Automation(opts);
}

// automations/defaults/crash-intake/index.ts
var automation = defineAutomation({
  name: "Crash intake",
  description: "Files each crash report a bot posts in a channel as one bug ticket, notes repeats on it, and files a high-priority bug when a fixed crash comes back.",
  config: {
    channel: { type: "channel", label: "Crash report channel", required: true },
    projectId: { type: "project", label: "Project", required: true },
    bugType: { type: "string", label: "Bug ticket type", default: "bug" },
    label: { type: "string", label: "High-priority label", default: "high-priority" }
  }
});
automation.on("chat.bot_message.posted", async (payload, ctx) => {
  const { channel, projectId, bugType, label } = ctx.config;
  if (!channel || !projectId) {
    ctx.log("skipped: no crash report channel or project configured", { channel, projectId });
    return false;
  }
  if (payload.conversation_id !== channel)
    return true;
  const result = await ctx.api.request("POST", "/api/crash-reports", {
    project_id: projectId,
    bug_type: bugType,
    label,
    message_id: payload.message_id,
    content: payload.content,
    embeds: payload.embeds ?? []
  });
  ctx.log(`crash report ${result.outcome}`, { ticketId: result.ticket_id, reason: result.reason });
  return true;
});
var crash_intake_default = automation;
export {
  crash_intake_default as default
};
