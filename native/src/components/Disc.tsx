import { View } from "react-native";
import { useCSSVariable } from "uniwind";

import { Check, X, type Glyph } from "@/components/ui/glyphs";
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
  // How it ended, on the disc's edge.
  badge?: "success" | "destructive" | undefined;
  className?: string | undefined;
}

// What a row is about, as a glyph on a round tint of its own hue; grey when it says nothing about how things stand.
export const Disc = ({ icon: Icon, tone = "muted", size = 38, badge, className }: DiscProps) => {
  const [ink, ground] = useCSSVariable([INK[tone], "--color-background"]);
  const Mark = badge === "success" ? Check : X;
  return (
    <View style={{ width: size, height: size }} className={cn("items-center justify-center rounded-full", FILL[tone], className)}>
      <Icon size={Math.round(size * 0.48)} color={String(ink)} />
      {badge && (
        <View className={cn("absolute -bottom-0.5 -right-0.5 size-[18px] items-center justify-center rounded-full border-2 border-background", badge === "success" ? "bg-success" : "bg-destructive")}>
          <Mark size={10} color={String(ground)} />
        </View>
      )}
    </View>
  );
};
