import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { LevelGlyph } from "@/components/access/LevelGlyph";

const titleOf = (level: number, rungs: number) => render(<LevelGlyph level={level} rungs={rungs} />).container.firstElementChild?.getAttribute("title");

describe("LevelGlyph", () => {
  it("names each slot in its tooltip the same way whatever the area's ladder: held, not held, or not offered here", () => {
    expect(titleOf(2, 3)).toBe("Read and Write held, Delete not held");
    expect(titleOf(2, 2)).toBe("Read and Write held, Delete not offered here");
    expect(titleOf(1, 1)).toBe("Read held, Write and Delete not offered here");
  });
});
