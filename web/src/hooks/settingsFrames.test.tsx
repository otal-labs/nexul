import type { QueryKey } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";

import { getLicenseKey } from "@/ee/hooks/LicenseHooks";
import { authFollower } from "@/hooks/AuthHooks";
import { automationHostFollower } from "@/hooks/AutomationHostHooks";
import { bookingFollower } from "@/hooks/BookingHooks";
import { ciReportFollower } from "@/hooks/CIReportHooks";
import { computerSetupFollower } from "@/hooks/ComputerSetupHooks";
import { connectorFollower } from "@/hooks/ConnectorsHooks";
import { dnsFollower, getDnsTrialSettingsKey } from "@/hooks/DnsHooks";
import { docsMirrorFollower } from "@/hooks/DocsMirrorHooks";
import { errorFollower } from "@/hooks/ErrorHooks";
import { integrationFollower } from "@/hooks/IntegrationHooks";
import { issueSyncFollower } from "@/hooks/IssueSyncHooks";
import { labelFollower } from "@/hooks/LabelHooks";
import { machineFollower } from "@/hooks/MachineHooks";
import { pairingFollower } from "@/hooks/PairingHooks";
import { projectLinkFollower } from "@/hooks/PairingProjectHooks";
import { passkeyFollower } from "@/hooks/PasskeyHooks";
import { reviewFollower } from "@/hooks/ReviewHooks";
import { runnerFollower } from "@/hooks/RunnerHooks";
import { stackFollower } from "@/hooks/StackHooks";
import type { LiveFollower } from "@/lib/live";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const names = ["getAllLabels", "p-1"];
const colors = ["getLabelColors", "p-1", ["bug"]];
const otherColors = ["getLabelColors", "p-2", ["bug"]];

interface Case {
  topic: string;
  follower: LiveFollower;
  payload: object;
  held: [QueryKey, unknown][];
  stale: QueryKey[];
}

const labels: Case["held"] = [[names, ["bug"]], [colors, { bug: "cyan" }], [otherColors, { bug: "cyan" }], [["getLabelColors", "p-1", undefined], {}]];

const connections: Case["held"] = [
  [["connectors"], []], [["connector-app-config", "github"], {}], [["connector-app-config", "cloudflare"], {}], [["repository-installations"], []], [["repositories", ""], []],
];

const instance: Case["held"] = [[["getSettings"], {}], [[getLicenseKey], {}], [["getBootstrapStatus"], {}]];

describe("settings somebody else changed", () => {
  it.each<[string, Case]>([
    ["a label's new color", { topic: "ticket.label_colors_changed", follower: labelFollower, payload: { project_id: "p-1", label: "bug", color: "lime" }, held: labels, stale: [colors] }],
    ["a color the page has already", { topic: "ticket.label_colors_changed", follower: labelFollower, payload: { project_id: "p-1", label: "bug", color: "cyan" }, held: labels, stale: [] }],
    ["a deleted label", { topic: "ticket.label_colors_changed", follower: labelFollower, payload: { project_id: "p-1", label: "bug" }, held: labels, stale: [names] }],
    ["a label made", { topic: "ticket.label_colors_changed", follower: labelFollower, payload: { project_id: "p-1", label: "infra", color: "lime" }, held: labels, stale: [names] }],
    [
      "CI reports switched",
      { topic: "project.ci_reports_changed", follower: ciReportFollower, payload: { project_id: "p-1" }, held: [[["getProjectCIReports", "p-1"], {}], [["getProjectCIReports", "p-2"], {}]], stale: [["getProjectCIReports", "p-1"]] },
    ],
    [
      "an issue sync saved",
      { topic: "project.issue_sync_changed", follower: issueSyncFollower, payload: { project_id: "p-1" }, held: [[["getIssueSyncs", "p-1"], []], [["getIssueSyncs", "p-2"], []]], stale: [["getIssueSyncs", "p-1"]] },
    ],
    [
      "a linked pull request reviewed",
      { topic: "ticket.evidence_changed", follower: reviewFollower, payload: { ticket_id: "t-1", cause: "review" }, held: [[["getReviewsByTicket", "t-1"], []], [["getReviewsByTicket", "t-2"], []]], stale: [["getReviewsByTicket", "t-1"]] },
    ],
    [
      "a docs mirror changed",
      { topic: "doc.mirror.changed", follower: docsMirrorFollower, payload: { project_id: "p-1" }, held: [[["getDocsMirror", "p-1"], null], [["getDocsMirror", "p-2"], null]], stale: [["getDocsMirror", "p-1"]] },
    ],
    [
      "a machine renamed",
      {
        topic: "machine.updated",
        follower: machineFollower,
        payload: { machine_id: "m-1" },
        held: [[["machines"], []], [["machines", "deployable"], []], [["machineMetrics", "m-1"], {}], [["machineMetrics", "m-2"], {}], [["runners"], []], [["runnerQueue"], []]],
        stale: [["machines"], ["machines", "deployable"], ["machineMetrics", "m-1"], ["runners"], ["runnerQueue"]],
      },
    ],
    [
      "a machine whose stacks are open renamed",
      { topic: "machine.updated", follower: stackFollower, payload: { machine_id: "m-1" }, held: [[["getStacks", "ws-1"], []], [["getStack", "s-1"], {}], [["getStack", "s-1", "nexul-access"], {}]], stale: [["getStacks", "ws-1"], ["getStack", "s-1"]] },
    ],
    ["a code made or revoked", { topic: "runner.enrollments_changed", follower: runnerFollower, payload: { user_id: "u-1" }, held: [[["runnerEnrollments"], []], [["runners"], []]], stale: [["runnerEnrollments"]] }],
    [
      "an automations host removed",
      {
        topic: "automation.host_changed",
        follower: automationHostFollower,
        payload: { host_id: "h-1", machine: "prod" },
        held: [[["automationHosts"], []], [["getAutomations", "ws-1"], [{ host_id: "h-1" }]], [["getAutomations", "ws-2"], [{ host_id: null }]], [["getAutomation", "a-1"], { host_id: "h-1" }], [["getAutomation", "a-2"], { host_id: null }]],
        stale: [["automationHosts"], ["getAutomations", "ws-1"], ["getAutomation", "a-1"]],
      },
    ],
    ["an integration added", { topic: "integration.changed", follower: integrationFollower, payload: { install_id: "i-1" }, held: [[["getIntegrations"], []]], stale: [["getIntegrations"]] }],
    [
      "the GitHub connector disconnected",
      { topic: "connector.changed", follower: connectorFollower, payload: { connector_id: "github" }, held: connections, stale: [["connectors"], ["connector-app-config", "github"], ["repository-installations"], ["repositories", ""]] },
    ],
    [
      "another connector connected",
      { topic: "connector.changed", follower: connectorFollower, payload: { connector_id: "cloudflare" }, held: connections, stale: [["connectors"], ["connector-app-config", "cloudflare"]] },
    ],
    [
      "the person's own computer order, defaults or project link",
      {
        topic: "computer.placement_changed",
        follower: { "computer.placement_changed": (p: never, live) => Promise.all([pairingFollower, projectLinkFollower, computerSetupFollower].map((f) => f["computer.placement_changed"]?.(p, live))) },
        payload: { user_id: "u-1" },
        held: [[["getPairingDefaults"], {}], [["getProjectLinks"], []], [["getComputerSetup", "c-1"], {}], [["getLiveSessions"], []]],
        stale: [["getPairingDefaults"], ["getProjectLinks"], ["getComputerSetup", "c-1"]],
      },
    ],
    ["the person's booking page", { topic: "calendar.booking_page_changed", follower: bookingFollower, payload: { user_id: "u-1" }, held: [[["getMyBookingPage"], {}]], stale: [["getMyBookingPage"]] }],
    ["a passkey's new name", { topic: "passkey.renamed", follower: passkeyFollower, payload: { user_id: "u-1" }, held: [[["getPasskeys"], {}]], stale: [["getPasskeys"]] }],
    [
      "the instance's address",
      { topic: "instance.settings_changed", follower: authFollower, payload: { setting: "address" }, held: instance, stale: [["getSettings"], [getLicenseKey]] },
    ],
    [
      "a sign-in provider's app",
      { topic: "instance.settings_changed", follower: authFollower, payload: { setting: "google" }, held: instance, stale: [["getSettings"], ["getBootstrapStatus"]] },
    ],
    [
      "the DNS trials' window",
      { topic: "dns.trial_settings_changed", follower: dnsFollower, payload: { enabled: true }, held: [[[getDnsTrialSettingsKey], {}], [["dnsTrials"], []]], stale: [[getDnsTrialSettingsKey]] },
    ],
    [
      "a stack's error tracking",
      { topic: "error.tracking_changed", follower: errorFollower, payload: { stack_id: "s-1" }, held: [[["getStackErrors", "s-1", false], {}], [["getStackErrors", "s-2", false], {}]], stale: [["getStackErrors", "s-1", false]] },
    ],
    ["a note, which is no review", { topic: "ticket.evidence_changed", follower: reviewFollower, payload: { ticket_id: "t-1", cause: "note" }, held: [[["getReviewsByTicket", "t-1"], []]], stale: [] }],
  ])("rereads only what shows %s", async (_name, { topic, follower, payload, held, stale }) => {
    const client = seeded(held as [unknown[], unknown][]);
    await followFrame(follower, topic, payload, client);
    expect(held.map(([key]) => key).filter((key) => isStale(client, key as unknown[]))).toEqual(stale);
  });

  it("flips the watch switch of the stack the frame names without a request", async () => {
    const client = seeded([[["getStack", "s-1"], { watching: true }], [["getStack", "s-2"], { watching: true }]]);
    await followFrame(stackFollower, "stack.watching_changed", { stack_id: "s-1", watching: false }, client);
    expect([client.getQueryData(["getStack", "s-1"]), client.getQueryData(["getStack", "s-2"])]).toEqual([{ watching: false }, { watching: true }]);
    expect(isStale(client, ["getStack", "s-1"])).toBe(false);
  });
});
