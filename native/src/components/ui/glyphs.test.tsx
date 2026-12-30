import { render, screen } from "@testing-library/react-native";

// jest.setup.ts swaps the glyphs for silent boxes; this is the real module.
const { Check } = jest.requireActual<typeof import("@/components/ui/glyphs")>("@/components/ui/glyphs");

test("a screen reader meets a glyph only when it is labelled", async () => {
  await render(
    <>
      <Check />
      <Check aria-label="Done" />
    </>,
  );
  expect(screen.getAllByText(/[\ue000-\uf8ff]/)).toEqual([screen.getByRole("img", { name: "Done" })]);
});
