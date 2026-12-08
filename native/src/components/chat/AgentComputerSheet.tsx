import { useLocalSearchParams, useRouter } from "expo-router";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PickerRow } from "@/components/PickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { useAgentComputer } from "@/hooks/useAgentComputer";
import { cn } from "@/lib/utils";
import { computerName, computerReady, computerStateText } from "@/models/Computer";

// Picks the computer this conversation's @Agent turns run on, or the run order.
export const AgentComputerSheet = () => {
  const router = useRouter();
  const { conversationId } = useLocalSearchParams<{ conversationId: string }>();
  const { computers, computerId, error, isPending, pick } = useAgentComputer(conversationId);
  const choose = (id: string) => {
    pick(id);
    router.back();
  };

  return (
    <SheetBody role="radiogroup">
      <SheetTitle title="@Agent runs on" />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {!isPending && (
        <PickerRow label="Run order" meta="first ready" selected={computerId === ""} onPress={() => choose("")} leading={<View className="size-2.5" />} />
      )}
      {computers.map((computer) => (
        <PickerRow
          key={computer.id}
          label={computerName(computer)}
          meta={computerStateText(computer)}
          selected={computer.id === computerId}
          onPress={() => choose(computer.id)}
          leading={<View className={cn("size-2.5 rounded-full", computerReady(computer) ? "bg-success" : "bg-muted-foreground")} />}
        />
      ))}
    </SheetBody>
  );
};
