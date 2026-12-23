import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { createBrowserRouter, Link, RouterProvider } from "react-router";
import { afterEach, expect, it, vi } from "vitest";

import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsShell } from "@/components/settings/SettingsShell";
import { renderWithClient } from "@/test/renderWithClient";

const Page = () => {
  const [loaded, setLoaded] = useState(false);
  return (
    <SettingsShell section="instance" nav={<Link to="/#license">To the license</Link>}>
      <button onClick={() => setLoaded(true)}>Load</button>
      <SettingsCard id="license" title="License">None</SettingsCard>
      {loaded && <SettingsCard id="backups" title="Backups">Off</SettingsCard>}
    </SettingsShell>
  );
};

afterEach(() => {
  vi.restoreAllMocks();
  window.history.replaceState(null, "", "/");
});

it("lands on the card a link names, also one that shows up late or is on the page already", async () => {
  const landed: string[] = [];
  vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (this: Element) {
    landed.push(this.id);
  });
  window.history.replaceState(null, "", "/#backups");
  renderWithClient(<RouterProvider router={createBrowserRouter([{ path: "/", element: <Page /> }])} />);
  await screen.findByRole("heading", { name: "License" });
  expect(landed).toEqual([]);
  await userEvent.click(screen.getByRole("button", { name: "Load" }));
  expect(landed).toEqual(["backups"]);
  await userEvent.click(screen.getByRole("link", { name: "To the license" }));
  expect(landed).toEqual(["backups", "license"]);
});
