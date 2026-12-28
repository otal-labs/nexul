import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { DeployStrategy } from "@nexul/client-core/deployStates";

import { ServiceCard } from "@/components/service/ServiceCard";
import type { Stack } from "@/models/Stack";

const access = vi.hoisted(() => ({ areas: ["stacks"] as string[] }));
const manage = vi.hoisted(() => ({ stack: false }));
vi.mock("@/hooks/useCanManageAccess", () => ({ useCanManageAccess: (entity?: { type: string }) => entity?.type === "stack" && manage.stack }));
vi.mock("@/hooks/AccessHooks", () => ({ useAreaAccess: () => (area: string) => access.areas.includes(area) }));

beforeEach(() => {
  access.areas = ["stacks"];
  manage.stack = false;
});

const baseService = (overrides: Partial<Stack> = {}): Stack => ({
  id: "svc-1",
  project_id: "proj-1",
  name: "api",
  slug: "api",
  machine: "prod",
  managed: true,
  strategy: DeployStrategy.Compose,
  created_at: "",
  updated_at: "",
  ...overrides,
});

const renderCard = (service: Stack) =>
  render(
    <MemoryRouter>
      <ServiceCard service={service} />
    </MemoryRouter>,
  );

describe("ServiceCard", () => {
  it("opens Permissions… on a right-click for whoever may set the stack's rules, and keeps the browser's menu otherwise", async () => {
    const user = userEvent.setup();
    const { unmount } = renderCard(baseService());
    await user.pointer({ keys: "[MouseRight]", target: screen.getByText("api") });
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    unmount();

    manage.stack = true;
    renderCard(baseService());
    await user.pointer({ keys: "[MouseRight]", target: screen.getByText("api") });
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Permissions…"]);
  });

  it("names the machine, then the repository a repo-driven service builds from", () => {
    renderCard(
      baseService({
        machine: "prod-eu-west-01",
        build_source: { repo_owner: "oscar", repo_name: "api", branch: "main" },
      }),
    );
    expect(screen.getByText("prod-eu-west-01").parentElement).toHaveTextContent("on prod-eu-west-01");
    expect(screen.getByText("oscar/api").parentElement).toHaveTextContent("from oscar/api");
    expect(screen.getByLabelText("compose")).toBeInTheDocument();
  });

  it("falls back to the machine for image-only services", () => {
    renderCard(baseService({ machine: "prod-eu-west-01" }));
    expect(screen.getByText("prod-eu-west-01")).toBeInTheDocument();
  });

  it("links to the service detail page", () => {
    renderCard(baseService());
    expect(screen.getByRole("link", { name: /api/ })).toHaveAttribute(
      "href",
      "/acme/stacks/svc-1",
    );
  });

  it("renders a plain row, not a link, when the viewer can't read stacks", () => {
    access.areas = [];
    renderCard(baseService());
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.getByText("api")).toBeInTheDocument();
  });
});
