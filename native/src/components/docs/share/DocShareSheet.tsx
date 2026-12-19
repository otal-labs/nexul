import { useLocalSearchParams } from "expo-router";
import { ScrollView, useWindowDimensions, View } from "react-native";

import { ShareLinkCreate } from "@/components/docs/share/ShareLinkCreate";
import { ShareLinkRow } from "@/components/docs/share/ShareLinkRow";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Text } from "@/components/ui/text";
import { useFetchDoc } from "@/hooks/DocHooks";
import { useFetchDocShareLinks } from "@/hooks/DocShareLinkHooks";

// A doc's read-only links: a new one shows its address once, and each live one says who made it, when it ends and was last opened.
export const DocShareSheet = () => {
  const { docId, projectId } = useLocalSearchParams<{ docId: string; projectId: string }>();
  const { data: doc } = useFetchDoc(docId);
  const { data: links, error, isPending } = useFetchDocShareLinks(docId);
  // The sheet fits its content, so a new address and a few links at the largest text scroll inside it instead of running off screen.
  const maxHeight = useWindowDimensions().height * 0.7;
  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title="Share link" className="px-0 pb-0" />
      <ScrollView style={{ maxHeight }} contentContainerClassName="gap-4">
        <Text className="text-row text-muted-foreground">Anyone with a link reads this doc without signing in: its text only, with no comments, files or names.</Text>
        <ShareLinkCreate docId={docId} projectId={projectId} archived={doc?.archived ?? false} />
        <View className="gap-2">
          <Microheader className="px-1">Live links</Microheader>
          {isPending && <LoadingDisplay message="Loading the links" />}
          {error && <ErrorDisplay error={error} className="px-0" />}
          {links && links.length === 0 && <EmptyRow message="No live links." />}
          {links && links.length > 0 && (
            <View className="overflow-hidden rounded-xl border border-border bg-card" aria-label="Live links">
              {links.map((link, i) => (
                <ShareLinkRow key={link.id} link={link} projectId={projectId} first={i === 0} />
              ))}
            </View>
          )}
        </View>
      </ScrollView>
    </SheetBody>
  );
};
