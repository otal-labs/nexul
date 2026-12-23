import { render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { describe, expect, it } from "vitest";

import {
  isInstanceSection,
  SettingsNav,
  visibleSettingsSections,
  type SettingsSection,
  type SettingsVisibility,
} from "@/components/settings/SettingsNav";

const nothing: SettingsVisibility = {
  instanceSections: [],
  showGeneral: false,
  showInterviewTemplate: false,
  showMentionLayout: false,
  showRules: false,
  showNotifications: false,
  showGitHosts: false,
  showTeam: false,
  showImport: false,
  showExport: false,
};

const everything: SettingsVisibility = {
  instanceSections: ["instance", "sign-in", "connectors", "dns", "templates"],
  showGeneral: true,
  showInterviewTemplate: true,
  showMentionLayout: true,
  showRules: true,
  showNotifications: true,
  showGitHosts: true,
  showTeam: true,
  showImport: true,
  showExport: true,
};

// What ConfigurationPage hands the nav: the visible sections with the instance ones taken out.
const workspaceSections = (visibility: SettingsVisibility) =>
  visibleSettingsSections(visibility).filter((section) => !isInstanceSection(section));

const renderNav = (sections: SettingsSection[], active: SettingsSection = "danger") =>
  render(
    <MemoryRouter initialEntries={["/acme/configuration"]}>
      <SettingsNav active={active} sections={sections} />
    </MemoryRouter>,
  );

describe("SettingsNav", () => {
  it("lists the workspace sections under /configuration in their groups, and none of the instance ones", () => {
    renderNav(workspaceSections(everything));
    const nav = within(screen.getByRole("navigation", { name: "Configuration sections" }));
    expect(nav.getAllByRole("listitem").map((item) => item.textContent)).toEqual([
      "Workspace",
      "General",
      "Rules for agents",
      "Notifications",
      "Git hosts",
      "Import",
      "Export",
      "Templates",
      "Interview template",
      "Mention chips",
      "Danger zone",
    ]);
    expect(nav.getByRole("link", { name: "General" })).toHaveAttribute("href", "/acme/configuration/general");
    expect(nav.queryByRole("link", { name: "Plays" })).not.toBeInTheDocument();
  });

  it("hides every gated workspace section until its flag is set, leaving Danger zone", () => {
    renderNav(workspaceSections(nothing));
    expect(screen.getAllByRole("link").map((link) => link.textContent)).toEqual(["Danger zone"]);
  });
});
