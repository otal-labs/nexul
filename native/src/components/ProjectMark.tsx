import { SeededTile } from "@/components/SeededTile";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ProjectMarkProps {
  prefix: string;
  size?: "default" | "small";
}

// The project's first letter on a flat fill seeded from its key: a person's avatar, squared.
export const ProjectMark = ({ prefix, size = "default" }: ProjectMarkProps) => (
  <SeededTile seed={prefix} className={size === "default" ? "size-11 rounded-lg" : "size-7 rounded-[9px]"}>
    <Text maxFontSizeMultiplier={1} className={cn("font-semibold text-white", size === "default" ? "text-sheet-title" : "text-label")}>
      {prefix.slice(0, 1)}
    </Text>
  </SeededTile>
);
