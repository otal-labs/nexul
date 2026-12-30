import { QueryClientContext, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";

import { screenReads } from "@/lib/returnReads";

interface ScreenReadsProps {
  navigation: { isFocused: () => boolean; addListener: (event: "focus", listener: () => void) => () => void };
  children: ReactNode;
}

// Around every routed screen, so coming back to the app reads the one in front alone (ADR 0136).
export const ScreenReads = ({ navigation, children }: ScreenReadsProps) => {
  const app = useQueryClient();
  const [reads] = useState(() => screenReads(app, () => navigation.isFocused()));
  useEffect(() => navigation.addListener("focus", reads.catchUp), [navigation, reads]);
  return <QueryClientContext value={reads.client}>{children}</QueryClientContext>;
};

// What a navigator takes as its screenLayout, which it calls as a function and not as a component.
export const readsPerScreen = ({ navigation, children }: ScreenReadsProps) => <ScreenReads navigation={navigation}>{children}</ScreenReads>;
