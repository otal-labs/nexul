import type { HTMLAttributes } from "react";

import { cn } from "@/lib/utils";

interface ContainerProps extends HTMLAttributes<HTMLDivElement> {
  // "wide" for lists, grids and the records they open; "page" for settings, on the same left edge with its content held to a readable width.
  size?: "wide" | "page";
}

export const Container = ({ className, size = "wide", ...props }: ContainerProps) => (
  <div className={cn("mx-auto w-full max-w-7xl px-4 sm:px-6", size === "page" && "*:max-w-5xl", className)} {...props} />
);
