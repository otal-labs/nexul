import { useState } from "react";
import { ScrollView, View } from "react-native";

import { HtmlPageView } from "@/components/docs/HtmlPageView";
import { Button } from "@/components/ui/button";
import { AppWindow, Code, Play } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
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
  return (
    <View className="my-1 overflow-hidden rounded-xl bg-card">
      <View className="flex-row items-start gap-3 px-4 pb-3 pt-3.5">
        <Icon as={AppWindow} className="mt-px size-5 text-soft-foreground" />
        <View className="min-w-0 flex-1 gap-0.5">
          <Text className="text-label font-medium">Page from {author}</Text>
          <Text className="text-row text-muted-foreground">
            Runs their code in a sealed frame. Nexul never asks for a password or a code inside a page.
          </Text>
        </View>
      </View>
      <View className="flex-row flex-wrap gap-2 px-4 pb-3.5">
        {!running && (
          <Button size="sm" variant="outline" onPress={() => setRunning(true)} accessibilityLabel="Run page">
            <Icon as={Play} className="size-4" />
            <Text>Run</Text>
          </Button>
        )}
        <Button size="sm" variant="ghost" onPress={() => setSourceOpen((open) => !open)} accessibilityLabel={sourceOpen ? "Hide code" : "Show code"}>
          <Icon as={Code} className="size-4 text-muted-foreground" />
          <Text>{sourceOpen ? "Hide code" : "Show code"}</Text>
        </Button>
      </View>
      {running && (
        <View className="px-4 pb-4">
          <HtmlPageView code={code} {...(maxHeight !== undefined && { maxHeight })} />
        </View>
      )}
      {sourceOpen && (
        <ScrollView nestedScrollEnabled className="max-h-80 bg-secondary" contentContainerClassName="px-4 py-3">
          <Text selectable className="font-mono text-micro">
            {code}
          </Text>
        </ScrollView>
      )}
    </View>
  );
};
