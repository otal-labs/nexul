import { Stack, useRouter } from "expo-router";
import Flag from "lucide-react-native/icons/flag";
import Link2 from "lucide-react-native/icons/link-2";
import Lock from "lucide-react-native/icons/lock";
import { ScrollView, View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { CalendarTitleContext } from "@/components/chat/calendarTitle";
import { DocBody } from "@/components/docs/DocBody";
import { DocPublicRow } from "@/components/docs/DocPublicRow";
import { DocChangesPanel } from "@/components/docs/changes/DocChangesPanel";
import { DocCommentsSection } from "@/components/docs/comments/DocCommentsSection";
import { ActiveRunLine } from "@/components/plays/ActiveRunLine";
import { TargetPlaysSection } from "@/components/plays/TargetPlaysSection";
import { DocQuestionsPanel } from "@/components/docs/clarification/DocQuestionsPanel";
import { DocViewSwitch } from "@/components/docs/clarification/DocViewSwitch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { RelativeTime } from "@/components/RelativeTime";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Button } from "@/components/ui/button";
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

const DocMeta = ({ doc }: { doc: Doc }) => (
  <>
    <Text className="font-mono text-xs text-muted-foreground">
      v{doc.version} · updated <RelativeTime iso={doc.updated_at} />
    </Text>
    {doc.locked && (
      <View className="flex-row items-center gap-1">
        <Icon as={Lock} size={12} className="text-muted-foreground" />
        <Text className="font-mono text-xs text-muted-foreground">Locked</Text>
      </View>
    )}
  </>
);

// The phone's doc has no menu, so the web's Share link and Report a problem sit at the foot of the doc side.
const DocFootActions = ({ doc }: { doc: Doc }) => {
  const router = useRouter();
  const params = { docId: doc.id, projectId: doc.project_id };
  return (
    <View className="mt-5 flex-row flex-wrap gap-2 px-4">
      <Button variant="outline" onPress={() => router.push({ pathname: "/more/docs/share", params })}>
        <Icon as={Link2} size={16} className="text-foreground" />
        <Text>Share link</Text>
      </Button>
      <ActionButton
        permission="tickets:write"
        projectId={doc.project_id}
        verb="report problems"
        name="Report a problem"
        variant="outline"
        onPress={() => router.push({ pathname: "/more/docs/report", params })}
      >
        <Icon as={Flag} size={16} className="text-foreground" />
        <Text>Report a problem</Text>
      </ActionButton>
    </View>
  );
};

const DocSides = ({ doc, openedOn }: { doc: Doc; openedOn: DocView }) => {
  const { switchable, questions, waiting, changes, view, setView } = useDocView(doc.id, openedOn);
  return (
    <>
      <ScreenHeader title={doc.title} meta={<DocMeta doc={doc} />} className="pt-2" />
      <DocPublicRow doc={doc} />
      {switchable && <DocViewSwitch view={view} questions={questions} waiting={waiting} changes={changes} onChange={setView} />}
      {view === "doc" && <ActiveRunLine targetType="doc" targetId={doc.id} tab="more" className="mx-3 mb-3" />}
      {view === "doc" && (
        <View className="mx-3 rounded-xl border border-border bg-card px-4 py-5">
          <CalendarTitleContext value={doc.title}>
            <DocBody body={doc.body} />
          </CalendarTitleContext>
        </View>
      )}
      {view === "doc" && (
        <View className="mt-5">
          <DocCommentsSection doc={doc} />
        </View>
      )}
      {view === "doc" && (
        <View className="mt-5 px-4">
          <TargetPlaysSection targetType="doc" targetId={doc.id} projectId={doc.project_id} tab="more" />
        </View>
      )}
      {view === "doc" && <DocFootActions doc={doc} />}
      {view === "questions" && <DocQuestionsPanel doc={doc} />}
      {view === "changes" && <DocChangesPanel doc={doc} />}
    </>
  );
};

// The title stays out of the sheet; the body is a sheet on the canvas, the way the web lays a doc out.
export const DocScreen = ({ docId, openedOn = "doc" }: DocScreenProps) => {
  const { data: doc, error, isPending } = useFetchDoc(docId);

  return (
    <ProjectRevokedGate projectId={doc?.project_id}>
      <View className="flex-1 bg-background">
        <Stack.Screen options={{ title: "Doc" }} />
        {isPending && <LoadingDisplay message="Loading the doc" />}
        {error && <ErrorDisplay error={error} notFound="This doc doesn't exist or was deleted." />}
        {doc && (
          <ScrollView contentContainerClassName="pb-8" keyboardShouldPersistTaps="handled">
            <DocSides doc={doc} openedOn={openedOn} />
          </ScrollView>
        )}
      </View>
    </ProjectRevokedGate>
  );
};
