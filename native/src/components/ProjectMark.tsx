import { SeededTile } from "@/components/SeededTile";
import { Text } from "@/components/ui/text";

// The project's first letter on a flat fill seeded from its key: a person's avatar, squared.
export const ProjectMark = ({ prefix }: { prefix: string }) => (
  <SeededTile seed={prefix} className="size-7 rounded-[9px]">
    <Text maxFontSizeMultiplier={1} className="text-label font-semibold text-white">
      {prefix.slice(0, 1)}
    </Text>
  </SeededTile>
);
