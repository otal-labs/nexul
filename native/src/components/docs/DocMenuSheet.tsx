import { useLocalSearchParams, useRouter } from "expo-router";
import { View } from "react-native";

import { ActionRow } from "@/components/action/ActionRow";
import { DocPublicRow } from "@/components/docs/DocPublicRow";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Flag, Link2, MessageSquare, Zap } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Well } from "@/components/Well";
import { useFetchDoc } from "@/hooks/DocHooks";

// Everything there is to do with a doc besides reading it.
export const DocMenuSheet = () => {
  const router = useRouter();
  const { docId, projectId } = useLocalSearchParams<{ docId: string; projectId: string }>();
  const { data: doc } = useFetchDoc(docId);
  const params = { docId, projectId };
  const comment = () => {
    router.back();
    router.push({ pathname: "/more/docs/comment", params: { docId } });
  };
  const plays = () => {
    router.back();
    router.push({ pathname: "/more/docs/plays", params });
  };
  return (
    <SheetBody>
      <SheetTitle title={doc?.title ?? "Doc"} />
      <View className="gap-3 px-3">
        <Well className="bg-popover-card">
          <ActionRow permission="docs:thread" projectId={projectId} verb="comment on docs" icon={MessageSquare} name="Comment on a passage" onPress={comment} />
          <Row inset leading={<Icon as={Zap} className="size-[21px] text-soft-foreground" />} title="Plays and runs" onPress={plays} />
          <Row
            inset
            leading={<Icon as={Link2} className="size-[21px] text-soft-foreground" />}
            title="Share link"
            onPress={() => router.replace({ pathname: "/more/docs/share", params })}
          />
          <ActionRow
            permission="tickets:write"
            projectId={projectId}
            verb="report problems"
            icon={Flag}
            name="Report a problem"
            onPress={() => router.replace({ pathname: "/more/docs/report", params })}
          />
        </Well>
        {doc && <DocPublicRow doc={doc} />}
      </View>
    </SheetBody>
  );
};
