import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { DeployStatus, DeployStrategy } from "@nexul/client-core/deployStates";

import { DeployRow } from "@/components/service/DeployRow";
import type { Deploy } from "@/models/Stack";

const access = vi.hoisted(() => ({ areas: ["deploys"] as string[] }));
vi.mock("@/hooks/AccessHooks", () => ({ useAreaAccess: () => (area: string) => access.areas.includes(area) }));
vi.mock("@/hooks/usePersonNamer", () => ({ useActorNamer: () => (by?: string) => by }));

beforeEach(() => {
  access.areas = ["deploys"];
});

const deploy: Deploy = {
  id: "d-1",
  kind: "build",
  stack_id: "stack-1",
  service: "api",
  target: "instance",
  image: "",
  status: DeployStatus.Running,
  strategy: DeployStrategy.Compose,
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
};

describe("DeployRow", () => {
  it("links the row to the deploy's log page", () => {
    render(
      <MemoryRouter>
        <ul>
          <DeployRow deploy={deploy} current={false} />
        </ul>
      </MemoryRouter>,
    );
    const link = screen.getByRole("link");
    expect(link).toHaveAttribute("href", "/acme/stacks/stack-1/deploys/d-1");
    expect(link).toHaveTextContent("repository");
    expect(link).not.toHaveTextContent("d-1");
  });

  it("renders a plain row, not a link, when the viewer can't read deploys", () => {
    access.areas = [];
    render(
      <MemoryRouter>
        <ul>
          <DeployRow deploy={deploy} current={false} />
        </ul>
      </MemoryRouter>,
    );
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.getAllByText("build").length).toBeGreaterThan(0);
  });

  it("leaves the source out, with no placeholder, when nobody and no rule started the deploy", () => {
    render(
      <MemoryRouter>
        <ul>
          <DeployRow deploy={{ ...deploy, kind: "deploy", image: "registry.example.com/acme/api:1.4.0" }} current={false} />
        </ul>
      </MemoryRouter>,
    );
    expect(screen.queryByText("—")).not.toBeInTheDocument();
  });
});
