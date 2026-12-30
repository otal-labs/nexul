import { render, screen } from "@testing-library/react-native";

import { Orbit } from "@/components/Orbit";

const endless = () => JSON.stringify(screen.toJSON()).includes('"animationIterationCount":"infinite"');

// Drawn without a pause, the mark beside the bar kept the phone rendering 77 frames a second while nobody touched it.
test("only a loader turns without a stop; a mark that says a play runs rests between turns", async () => {
  const { rerender } = await render(<Orbit size={28} spinning />);
  expect(endless()).toBe(true);

  await rerender(<Orbit size={28} live />);
  expect(endless()).toBe(false);
});
