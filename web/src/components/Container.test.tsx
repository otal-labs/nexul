import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Container } from "@/components/Container";

const boxOf = (size: "wide" | "page") => {
  const { container } = render(<Container size={size} />);
  return (container.firstElementChild as HTMLElement).className.split(" ");
};

describe("Container", () => {
  it("gives settings the list pages' box, so the left edge holds between them", () => {
    const page = boxOf("page");
    expect(page).toEqual(expect.arrayContaining(boxOf("wide")));
    expect(page).toContain("*:max-w-5xl");
  });
});
