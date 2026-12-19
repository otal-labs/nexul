import AppWindow from "lucide-react-native/icons/app-window";
import Code from "lucide-react-native/icons/code";
import Play from "lucide-react-native/icons/play";
import { useState } from "react";
import { ScrollView, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { HtmlPageView } from "@/components/docs/HtmlPageView";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";

interface HeldHtmlPageProps {
  code: string;
  // author names whose text the page is, such as "this ticket".
  author: string;
  maxHeight?: number;
}

// A page in text that may be a stranger's: named, and run only on the reader's tap, so opening the text runs nothing
// and asks no other server for anything.
export const HeldHtmlPage = ({ code, author, maxHeight }: HeldHtmlPageProps) => {
  const [running, setRunning] = useState(false);
  const [sourceOpen, setSourceOpen] = useState(false);
  const muted = String(useCSSVariable("--color-muted-foreground"));
  return (
    <View className="overflow-hidden rounded-md border border-border bg-card">
      <View className="flex-row items-start gap-2 p-3">
        <AppWindow size={16} color={muted} />
        <View className="min-w-0 flex-1 gap-0.5">
          <Text className="text-row font-medium">Page from {author}</Text>
          <Text variant="muted" className="text-xs">
            Runs their code in a sealed frame. Nexul never asks for a password or a code inside a page.
          </Text>
        </View>
      </View>
      <View className="flex-row flex-wrap gap-2 px-3 pb-3">
        {!running && (
          <Button size="sm" variant="outline" onPress={() => setRunning(true)} accessibilityLabel="Run page">
            <Play size={14} color={muted} />
            <Text>Run</Text>
          </Button>
        )}
        <Button size="sm" variant="ghost" onPress={() => setSourceOpen((open) => !open)} accessibilityLabel={sourceOpen ? "Hide code" : "Show code"}>
          <Code size={14} color={muted} />
          <Text>{sourceOpen ? "Hide code" : "Show code"}</Text>
        </Button>
      </View>
      {running && (
        <View className="border-t border-border px-3 py-2">
          <HtmlPageView code={code} {...(maxHeight !== undefined && { maxHeight })} />
        </View>
      )}
      {sourceOpen && (
        <ScrollView nestedScrollEnabled className="max-h-80 border-t border-border bg-surface-2" contentContainerClassName="px-3 py-2">
          <Text selectable className="font-mono text-xs leading-4">
            {code}
          </Text>
        </ScrollView>
      )}
    </View>
  );
};
