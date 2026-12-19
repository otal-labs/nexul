import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useReportDoc } from "@/hooks/TicketHooks";

// The web's caps, so a report the phone sends is never refused for its length.
const TEXT_MAX = 4000;
const QUOTE_MAX = 2000;

// Reports a problem with a doc: it joins the doc's open feedback ticket, or opens one on the project's board.
export const ReportDocSheet = () => {
  const router = useRouter();
  const { docId, projectId } = useLocalSearchParams<{ docId: string; projectId: string }>();
  const [text, setText] = useState("");
  const [quote, setQuote] = useState("");
  const report = useReportDoc();

  if (report.data) {
    return (
      <SheetBody className="gap-4 px-5">
        <SheetTitle title={report.data.joined ? "Added to the open feedback ticket" : "Feedback ticket opened"} className="px-0 pb-0" />
        <Text className="text-body leading-[22px] text-muted-foreground">
          {report.data.joined ? "This doc already had an open feedback ticket, so your report went on its thread." : "Your report opened a ticket on the project's board."}
        </Text>
        <Button variant="outline" onPress={() => router.replace(`/board/ticket/${report.data.ticket.id}`)}>
          <Text>Open the ticket</Text>
        </Button>
        <Button onPress={() => router.back()}>
          <Text>Done</Text>
        </Button>
      </SheetBody>
    );
  }

  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title="Report a problem" className="px-0 pb-0" />
      <Text className="text-row text-muted-foreground">It goes on this doc&apos;s open feedback ticket, or opens one on the board.</Text>
      <Textarea aria-label="What's wrong?" placeholder="What's wrong?" value={text} onChangeText={setText} numberOfLines={4} maxLength={TEXT_MAX} autoFocus className="text-body" />
      <View className="gap-1">
        <Textarea aria-label="Passage (optional)" placeholder="Passage (optional)" value={quote} onChangeText={setQuote} numberOfLines={3} maxLength={QUOTE_MAX} className="text-body" />
        <Text className="text-xs text-muted-foreground">Everyone who can see this project&apos;s board will see it.</Text>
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
