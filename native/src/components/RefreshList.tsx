import { useState } from "react";
import { RefreshControl, type RefreshControlProps } from "react-native";
import { useCSSVariable } from "uniwind";

import { useScreenSpace } from "@/components/screen/Screen";

// Pull to refresh is progress, so its spinner is the ember on the popover surface.
// Android's ScrollView clones this element and passes the list in as children, so every prop is forwarded.
export const RefreshList = ({ refreshing, onRefresh, ...props }: RefreshControlProps) => {
  // The spinner comes down under the header, not behind it.
  const { top } = useScreenSpace();
  const [brand, popover] = useCSSVariable(["--color-brand", "--color-popover"]);
  // Only a pull shows the spinner: a list opened from its kept answer is read again behind it, and nobody waits for that.
  const [pulled, setPulled] = useState(false);
  const [wasRefreshing, setWasRefreshing] = useState(refreshing);
  if (wasRefreshing !== refreshing) {
    setWasRefreshing(refreshing);
    if (!refreshing) setPulled(false);
  }
  const pull = () => {
    setPulled(true);
    onRefresh?.();
  };
  return (
    <RefreshControl
      colors={[String(brand)]}
      tintColor={String(brand)}
      progressBackgroundColor={String(popover)}
      progressViewOffset={top}
      refreshing={pulled && refreshing}
      onRefresh={pull}
      {...props}
    />
  );
};
