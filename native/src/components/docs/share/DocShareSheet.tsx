import { useLocalSearchParams } from "expo-router";
import { ScrollView, useWindowDimensions } from "react-native";

import { ShareLinkCreate } from "@/components/docs/share/ShareLinkCreate";
import { ShareLinkRow } from "@/components/docs/share/ShareLinkRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchDoc } from "@/hooks/DocHooks";
import { useFetchDocShareLinks } from "@/hooks/DocShareLinkHooks";

// A doc's read-only links: a new one shows its address once, and each live one says who made it, when it ends and was last opened.
export const DocShareSheet = () => {
  const { docId, projectId } = useLocalSearchParams<{ docId: string; projectId: string }>();
  const { data: doc } = useFetchDoc(docId);
  const { data: links, error, isPending } = useFetchDocShareLinks(docId);
  // Android grows a fitted sheet only partly when a new address, row or confirm lands, so the body keeps one height and scrolls, its foot above the gesture bar.
  const height = useWindowDimensions().height * 0.55;
  return (
    <SheetBody>
      <SheetTitle title="Share link" className="pb-2" />
      <ScrollView style={{ height }} contentContainerClassName="gap-4 px-3">
        <Text className="px-2 text-label text-muted-foreground">Anyone with a link reads this doc without signing in: its text only, with no comments, files or names.</Text>
        <ShareLinkCreate docId={docId} projectId={projectId} archived={doc?.archived ?? false} />
        <Well title="Live links" className="bg-popover-card pb-2">
          {isPending && <Skeleton message="Loading the links" rows={2} mark={0} sub className="px-4" />}
          {error && <ErrorDisplay error={error} className="px-4" />}
          {links && links.length === 0 && <Text className="px-4 pb-2 text-label text-muted-foreground">No live links.</Text>}
          {links?.map((link) => <ShareLinkRow key={link.id} link={link} projectId={projectId} />)}
        </Well>
      </ScrollView>
    </SheetBody>
  );
};
