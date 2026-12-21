import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { ScrollView, View } from "react-native";

import { messageTicketAudience, messageTicketTitle } from "@nexul/client-core/messageTicket";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Microheader } from "@/components/Microheader";
import { ProjectPickerRow } from "@/components/ProjectPickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useFetchMessages, useFileMessageTicket } from "@/hooks/ChatHooks";
import { useTicketProjects } from "@/hooks/useTicketProjects";

// Files a message as a ticket in a project the viewer picks (ADR 0262); a message that already has one opens it instead.
export const MessageTicketSheet = () => {
  const router = useRouter();
  const { conversationId, messageId } = useLocalSearchParams<{ conversationId: string; messageId: string }>();
  const { data: messages } = useFetchMessages(conversationId);
  const message = messages?.find((m) => m.id === messageId && !m.deleted_at);
  const choices = useTicketProjects();
  const [typed, setTyped] = useState<string | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
  const file = useFileMessageTicket();
  const title = typed ?? (message ? messageTicketTitle(message) : "");
  const project = choices.find((p) => p.id === picked) ?? choices[0];

  const create = () => {
    if (!message || !project) return;
    file.mutate(
      { message, projectId: project.id, title: title.trim() },
      {
        onSuccess: ({ ticket, joined }) => {
          router.back();
          if (joined) router.push(`/board/ticket/${ticket.id}`, { withAnchor: true });
        },
      },
    );
  };

  if (!message) {
    return (
      <SheetBody className="gap-4 px-5">
        <SheetTitle title="Create ticket" className="px-0 pb-0" />
        <Text className="text-body leading-[22px] text-muted-foreground">This message is gone.</Text>
        <Button variant="outline" onPress={() => router.back()}>
          <Text>Close</Text>
        </Button>
      </SheetBody>
    );
  }

  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title="Create ticket" className="px-0 pb-0" />
      <Text className="text-body leading-[22px] text-muted-foreground">{"The message becomes the ticket's body, with who wrote it and a link back here."}</Text>
      <View className="gap-2">
        <Microheader>Title</Microheader>
        <Input accessibilityLabel="Title" value={title} onChangeText={setTyped} />
      </View>
      <View className="gap-2">
        <Microheader>Project</Microheader>
        <ScrollView className="-mx-5 max-h-56">
          {choices.map((p) => (
            <ProjectPickerRow key={p.id} project={p} selected={p.id === project?.id} onPress={(chosen) => setPicked(chosen.id)} />
          ))}
        </ScrollView>
        <Text className="text-xs leading-5 text-muted-foreground">{messageTicketAudience(project?.name)}</Text>
      </View>
      {file.error && <ErrorDisplay error={file.error} className="px-0" />}
      <ActionButton
        permission="tickets:write"
        projectId={project?.id}
        verb="create tickets"
        name="Create ticket"
        disabled={!project || title.trim() === "" || file.isPending}
        aria-busy={file.isPending}
        onPress={create}
      >
        <Text>{file.isPending ? "Creating…" : "Create ticket"}</Text>
      </ActionButton>
      <Button variant="outline" disabled={file.isPending} onPress={() => router.back()}>
        <Text>Cancel</Text>
      </Button>
    </SheetBody>
  );
};
