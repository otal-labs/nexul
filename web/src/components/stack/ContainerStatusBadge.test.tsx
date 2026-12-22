import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { ContainerStatus } from "@nexul/client-core/deployStates";

import { ContainerStatusBadge } from "@/components/stack/ContainerStatusBadge";

describe("ContainerStatusBadge", () => {
  it("shows a status the app does not know as its word instead of failing the page", () => {
    render(<ContainerStatusBadge status={"failed" as ContainerStatus} />);
    expect(screen.getByText("failed")).toBeInTheDocument();
  });
});
