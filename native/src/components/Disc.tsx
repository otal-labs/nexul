import { View } from "react-native";
import { useCSSVariable } from "uniwind";

import type { Glyph } from "@/components/ui/glyphs";
import { cn } from "@/lib/utils";

export type Tone = "brand" | "success" | "warning" | "info" | "merged" | "destructive" | "muted";

const FILL: Record<Tone, string> = {
  brand: "bg-brand/15",
  success: "bg-success/15",
  warning: "bg-warning-mark/15",
  info: "bg-info/15",
  merged: "bg-merged/15",
  destructive: "bg-destructive/15",
  muted: "bg-secondary",
};

const INK: Record<Tone, string> = {
  brand: "--color-brand",
  success: "--color-success",
  warning: "--color-warning",
  info: "--color-info",
  merged: "--color-merged",
  destructive: "--color-destructive",
  muted: "--color-soft-foreground",
};

interface DiscProps {
  icon: Glyph;
  tone?: Tone;
  size?: number;
  className?: string | undefined;
}

// What a row is about, as a glyph on a round tint of its own hue; grey when it says nothing about how things stand.
export const Disc = ({ icon: Icon, tone = "muted", size = 38, className }: DiscProps) => {
  const [ink] = useCSSVariable([INK[tone]]);
  return (
    <View style={{ width: size, height: size }} className={cn("items-center justify-center rounded-full", FILL[tone], className)}>
      <Icon size={Math.round(size * 0.48)} color={String(ink)} />
    </View>
  );
};
