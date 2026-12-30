import { View } from "react-native";

import { cn } from "@/lib/utils";

// How something stands, as one round spot of its hue: bg-success, bg-warning-mark, bg-destructive, bg-info, or grey.
export const Dot = ({ className }: { className: string }) => <View className={cn("size-[9px] shrink-0 rounded-full", className)} />;
