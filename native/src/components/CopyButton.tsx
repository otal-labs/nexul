import { setStringAsync } from "expo-clipboard";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Check, Copy } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

// Copies the value and says so with a check until the screen goes.
export const CopyButton = ({ value, what, label = "Copy" }: { value: string; what: string; label?: string }) => {
  const [copied, setCopied] = useState(false);
  const copy = () =>
    setStringAsync(value).then(
      () => setCopied(true),
      (error: unknown) => console.warn(`${what}: copy failed`, error),
    );
  return (
    <Button variant="outline" size="sm" onPress={copy}>
      <Icon as={copied ? Check : Copy} size={14} className={copied ? "text-success" : "text-foreground"} />
      <Text>{copied ? "Copied" : label}</Text>
    </Button>
  );
};
