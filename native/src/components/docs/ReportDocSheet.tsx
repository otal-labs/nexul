import { docPlainText } from "@nexul/client-core/docComments";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useMemo, useState } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { SelectableDocText } from "@/components/docs/SelectableDocText";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useFetchDoc } from "@/hooks/DocHooks";
import { useReportDoc } from "@/hooks/TicketHooks";
import { useOpenTicket } from "@/hooks/useOpenTicket";

// The web's caps, so a report the phone sends is never refused for its length.
const TEXT_MAX = 4000;
const QUOTE_MAX = 2000;

// Reports a problem with a doc: it joins the doc's open feedback ticket, or opens one on the project's board.
export const ReportDocSheet = () => {
  const router = useRouter();
  const openTicket = useOpenTicket("sheet");
  const { docId, projectId } = useLocalSearchParams<{ docId: string; projectId: string }>();
  const [text, setText] = useState("");
  const [quote, setQuote] = useState("");
  const report = useReportDoc();
  const { data: doc } = useFetchDoc(docId);
  const plain = useMemo(() => (doc ? docPlainText(doc.body).trim() : ""), [doc]);
  const [picking, setPicking] = useState(false);
  const [picked, setPicked] = useState("");

  if (report.data) {
    return (
      <SheetBody className="gap-4 px-5">
        <SheetTitle title={report.data.joined ? "Added to the open feedback ticket" : "Feedback ticket opened"} className="px-0 pb-0" />
        <Text className="text-body text-muted-foreground">
          {report.data.joined ? "This doc already had an open feedback ticket, so your report went on its thread." : "Your report opened a ticket on the project's board."}
        </Text>
        <Button variant="outline" onPress={() => openTicket(report.data.ticket.id)}>
          <Text>Open the ticket</Text>
        </Button>
        <Button onPress={() => router.back()}>
          <Text>Done</Text>
        </Button>
      </SheetBody>
    );
  }

  // The phone's rendered doc reports no selection, so the passage is picked from the doc's text in a field that does.
  if (picking) {
    return (
      <SheetBody className="gap-4 px-5">
        <SheetTitle title="Pick the passage" className="px-0 pb-0" />
        <SelectableDocText text={plain} onQuote={setPicked} />
        <Text numberOfLines={3} className="text-row text-muted-foreground">
          {picked === "" ? "Hold a word, then drag the handles over the text you mean." : picked}
        </Text>
        <Button
          disabled={picked === ""}
          onPress={() => {
            setQuote(picked.slice(0, QUOTE_MAX));
            setPicking(false);
          }}
        >
          <Text>Use this passage</Text>
        </Button>
        <Button variant="outline" onPress={() => setPicking(false)}>
          <Text>Back</Text>
        </Button>
      </SheetBody>
    );
  }

  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title="Report a problem" className="px-0 pb-0" />
      <Text className="text-row text-muted-foreground">It goes on this doc&apos;s open feedback ticket, or opens one on the board.</Text>
      <Textarea aria-label="What's wrong?" placeholder="What's wrong?" value={text} onChangeText={setText} numberOfLines={4} maxLength={TEXT_MAX} autoFocus />
      <View className="gap-1">
        <Textarea aria-label="Passage (optional)" placeholder="Passage (optional)" value={quote} onChangeText={setQuote} numberOfLines={3} maxLength={QUOTE_MAX} />
        <View className="flex-row flex-wrap items-center justify-between gap-2">
          <Text className="shrink text-row text-muted-foreground">Everyone who can see this project&apos;s board will see it.</Text>
          {plain !== "" && (
            <Button variant="ghost" size="sm" onPress={() => setPicking(true)}>
              <Text>Pick from the doc</Text>
            </Button>
          )}
        </View>
      </View>
      {report.error && <ErrorDisplay error={report.error} className="px-0" />}
      <ActionButton
        permission="tickets:write"
        projectId={projectId}
        verb="report problems"
        name="Send report"
        aria-busy={report.isPending}
        disabled={text.trim() === "" || report.isPending}
        onPress={() => report.mutate({ doc_id: docId, text: text.trim(), quote: quote.trim() })}
      >
        <Text>{report.isPending ? "Sending…" : "Send report"}</Text>
      </ActionButton>
    </SheetBody>
  );
};
