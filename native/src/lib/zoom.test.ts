import { clampPan, clampZoom } from "@/lib/zoom";

describe("zoom bounds", () => {
  it("keeps the scale between whole size and five times", () => {
    expect(clampZoom(0.2)).toBe(1);
    expect(clampZoom(9)).toBe(5);
  });

  it("lets a zoomed image slide only until its edge meets the frame", () => {
    expect(clampPan(500, 2, 400, 400)).toBe(200);
    expect(clampPan(-500, 2, 400, 400)).toBe(-200);
    // Letterboxed: at 1.5x a 200-tall image in a 400 frame still fits, so it cannot move.
    expect(clampPan(80, 1.5, 200, 400)).toBe(0);
  });
});
