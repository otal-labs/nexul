import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ServerUpdatedBanner } from "@/components/ServerUpdatedBanner";
import css from "@/index.css?raw";
import { useServerUpdateStore } from "@/stores/serverUpdateStore";

const reload = vi.fn();

vi.mock("@/api/client", () => ({ api: { get: () => new Promise(() => {}) } }));

beforeEach(() => {
  useServerUpdateStore.setState({ pendingVersion: null, starting: null });
  vi.stubGlobal("location", { ...window.location, reload });
});

afterEach(() => {
  vi.unstubAllGlobals();
  reload.mockReset();
});

describe("ServerUpdatedBanner", () => {
  it("names the new version and reloads the page on Reload", async () => {
    const user = userEvent.setup();
    useServerUpdateStore.setState({ pendingVersion: "v0.2.0-beta-331" });
    render(<QueryClientProvider client={new QueryClient()}><ServerUpdatedBanner /></QueryClientProvider>);
    expect(screen.getByRole("status")).toHaveTextContent("Nexul updated to v0.2.0-beta-331. Reload to use it.");

    await user.click(screen.getByRole("button", { name: "Reload" }));
    expect(reload).toHaveBeenCalledOnce();
  });

  it("hides on Dismiss", async () => {
    const user = userEvent.setup();
    useServerUpdateStore.setState({ pendingVersion: "v0.2.0-beta-331" });
    render(<QueryClientProvider client={new QueryClient()}><ServerUpdatedBanner /></QueryClientProvider>);
    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  it("shows how far a starting server has got", () => {
    useServerUpdateStore.setState({ starting: { version: "v0.4.0", step: "Updating the database: 12 of 71 changes", done: 12, total: 71 } });
    render(<QueryClientProvider client={new QueryClient()}><ServerUpdatedBanner /></QueryClientProvider>);
    expect(screen.getByRole("status")).toHaveTextContent("Nexul is updating to v0.4.0. Updating the database: 12 of 71 changes");
    const bar = screen.getByRole("progressbar", { name: "Server start" });
    expect(bar).toHaveAttribute("aria-valuenow", "12");
    expect(bar).toHaveAttribute("aria-valuemax", "71");
    expect(bar.firstElementChild).toHaveStyle({ width: `${(100 * 12) / 71}%` });
    expect(bar.firstElementChild).not.toHaveClass("busy-bar");
  });

  it("shows a plain restart, which has no count, as an indeterminate bar", () => {
    useServerUpdateStore.setState({ starting: { version: "v0.4.0", step: "Starting", done: 0, total: 0 } });
    render(<QueryClientProvider client={new QueryClient()}><ServerUpdatedBanner /></QueryClientProvider>);
    expect(screen.getByRole("status")).toHaveTextContent("Nexul is restarting. Starting");
    const bar = screen.getByRole("progressbar", { name: "Server start" });
    expect(bar).not.toHaveAttribute("aria-valuenow");
    expect(bar).not.toHaveAttribute("aria-valuemax");
    expect(bar).not.toHaveAttribute("aria-valuemin");
    expect(bar.firstElementChild).toHaveClass("busy-bar");
  });

  it("sweeps the indeterminate fill on translate, and holds it still, full and muted under reduced motion", () => {
    expect(css).toMatch(/@keyframes bar-sweep\s*\{\s*from\s*\{\s*translate:[^}]*\}\s*to\s*\{\s*translate:/);
    expect(css).toMatch(/@utility busy-bar\s*\{[^}]*@media \(prefers-reduced-motion: reduce\)\s*\{\s*width: 100%;\s*opacity: 0\.35;\s*animation: none;/);
  });
});
