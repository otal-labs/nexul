import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface SheetTitleProps {
  title: string;
  className?: string;
}

// What a sheet acts on.
export const SheetTitle = ({ title, className }: SheetTitleProps) => (
  <Text role="heading" className={cn("px-5 pb-3 pt-4 font-display text-sheet-title tracking-[-0.3px]", className)} numberOfLines={3}>
    {title}
  </Text>
);
