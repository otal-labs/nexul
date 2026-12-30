import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import { useCallback, useState } from "react";
import { View } from "react-native";

import { CalendarTitleContext } from "@/components/chat/calendarTitle";
import { DocChangesPanel } from "@/components/docs/changes/DocChangesPanel";
import { DocQuestionsPanel } from "@/components/docs/clarification/DocQuestionsPanel";
import { DocCommentCard } from "@/components/docs/comments/DocCommentCard";
import { DocCommentsHead } from "@/components/docs/comments/DocCommentsHead";
import { useDocCommentThreads, type CommentThread } from "@/components/docs/comments/useDocCommentThreads";
import { DocBody } from "@/components/docs/DocBody";
import { usePublicDocAddress } from "@/components/docs/DocPublicRow";
import { DocViewSwitch } from "@/components/docs/DocViewSwitch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ActiveRunLine } from "@/components/plays/ActiveRunLine";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { TimeAgo } from "@/components/RelativeTime";
import { KeyboardRoom } from "@/components/screen/KeyboardRoom";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenScroll, useScreenList } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { CapsuleButton } from "@/components/ui/capsule";
import { Ellipsis, Globe, Lock, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchDoc } from "@/hooks/DocHooks";
import { useDocView, type DocView } from "@/hooks/useDocView";
import type { Doc } from "@/models/Doc";

interface DocScreenProps {
  docId: string;
  // A notice about questions or a change request opens the screen on them.
  openedOn?: DocView;
}

const Mark = ({ icon, label }: { icon: Glyph; label: string }) => (
  <View className="flex-row items-center gap-1">
    <Icon as={icon} className="size-3.5 text-muted-foreground" />
    <Text className="text-label text-muted-foreground">{label}</Text>
  </View>
);

const DocMeta = ({ doc }: { doc: Doc }) => {
  const isPublic = !!usePublicDocAddress(doc);
  return (
    <>
      <Text className="text-label tabular-nums text-muted-foreground">
        v{doc.version} · updated <TimeAgo iso={doc.updated_at} />
      </Text>
      {doc.locked && <Mark icon={Lock} label="Locked" />}
      {isPublic && <Mark icon={Globe} label="Public" />}
    </>
  );
};

const noThreads: CommentThread[] = [];

// One list for every side, so the switch stays put while what is under it changes: the comments are its rows.
const DocSides = ({ doc, openedOn, error }: { doc: Doc; openedOn: DocView; error: Error | null }) => {
  const { progressViewOffset: _, ...list } = useScreenList();
  const { switchable, view, setView, ...sides } = useDocView(doc.id, openedOn);
  const [withResolved, setWithResolved] = useState(false);
  const { threads, resolved, docText, ...comments } = useDocCommentThreads(doc, withResolved);
  const reading = view === "comments";

  const renderItem = useCallback(
    ({ item }: { item: CommentThread }) => <DocCommentCard docId={doc.id} projectId={doc.project_id} docText={docText} comment={item.root} replies={item.replies} />,
    [doc.id, doc.project_id, docText],
  );

  return (
    <LegendList
      {...list}
      className="flex-1"
      data={reading ? threads : noThreads}
      keyExtractor={(thread) => thread.root.id}
      estimatedItemSize={180}
      keyboardShouldPersistTaps="handled"
      ListHeaderComponent={
        <>
          <RecordTitle title={doc.title} meta={<DocMeta doc={doc} />} />
          {error && <ErrorDisplay error={error} />}
          {switchable && <DocViewSwitch view={view} {...sides} onChange={setView} />}
          {view === "doc" && <ActiveRunLine targetType="doc" targetId={doc.id} tab="more" className="mx-4 mb-4" />}
          {view === "doc" && (
            <View className="px-5">
              <CalendarTitleContext value={doc.title}>
                <DocBody body={doc.body} />
              </CalendarTitleContext>
            </View>
          )}
          {reading && <DocCommentsHead doc={doc} empty={threads.length === 0} {...comments} />}
          {view === "questions" && <DocQuestionsPanel doc={doc} />}
          {view === "changes" && <DocChangesPanel doc={doc} />}
        </>
      }
      ListFooterComponent={
        reading && resolved > 0 ? (
          <Button variant="ghost" size="sm" className="ml-3 self-start" onPress={() => setWithResolved(!withResolved)}>
            <Text className="text-muted-foreground">{withResolved ? "Hide resolved" : `Show resolved (${resolved})`}</Text>
          </Button>
        ) : null
      }
      renderItem={renderItem}
    />
  );
};

// A doc opens on its text; what is said about it stands beside it as sides, and what can be done with it is in its menu.
export const DocScreen = ({ docId, openedOn = "doc" }: DocScreenProps) => {
  const router = useRouter();
  const { data: doc, error, isPending } = useFetchDoc(docId);
  return (
    <ProjectRevokedGate projectId={doc?.project_id}>
      <KeyboardRoom>
        <Screen
          title={doc?.title ?? "Doc"}
          actions={
            doc && <CapsuleButton icon={Ellipsis} label="More" onPress={() => router.push({ pathname: "/more/docs/menu", params: { docId: doc.id, projectId: doc.project_id } })} />
          }
        >
          {!doc && (
            <ScreenScroll>
              {isPending && <RecordSkeleton message="Loading the doc" />}
              {error && <ErrorDisplay error={error} notFound="This doc doesn't exist or was deleted." />}
            </ScreenScroll>
          )}
          {doc && <DocSides doc={doc} openedOn={openedOn} error={error} />}
        </Screen>
      </KeyboardRoom>
    </ProjectRevokedGate>
  );
};
