import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ErrorDisplay } from "@/components/ErrorDisplay";

describe("ErrorDisplay", () => {
  it("parses the backend error envelope", () => {
    render(<ErrorDisplay error={{ response: { data: { message: "bad", code: "bad", errors: { name: ["Name is required"] } } } }} />);
    expect(screen.getByText("Name is required")).toBeInTheDocument();
  });
});
