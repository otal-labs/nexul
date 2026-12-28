import type { Control } from "react-hook-form";

import { conversationLabel } from "@nexul/client-core/chat";

import { AutomationConfigSelect } from "@/components/automation/AutomationConfigSelect";
import { useFetchConversations } from "@/hooks/ChatHooks";
import type { AutomationConfigField } from "@/models/Automation";
import { useWorkspaceStore } from "@/stores/workspaceStore";

interface AutomationConfigChannelFieldProps {
  control: Control<Record<string, string>>;
  field: AutomationConfigField;
}

// The workspace's channels, for a "channel" config knob.
export const AutomationConfigChannelField = ({ control, field }: AutomationConfigChannelFieldProps) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: conversations = [] } = useFetchConversations(workspaceId);
  const options = conversations.filter((c) => c.kind === "channel").map((c) => ({ value: c.id, label: conversationLabel(c) }));
  return <AutomationConfigSelect control={control} name={field.key} options={options} placeholder="Select a channel" />;
};
