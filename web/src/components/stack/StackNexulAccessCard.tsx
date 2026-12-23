import { KeyRoundIcon } from "lucide-react";

import { conversationLabel } from "@nexul/client-core/chat";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFetchConversations } from "@/hooks/ChatHooks";
import { useEndStackNexulAccess, useFetchStackNexulAccess, useSaveStackNexulAccess } from "@/hooks/StackHooks";
import { useActionState } from "@/hooks/useActionState";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";
import type { StackNexulAccess, StackNexulRight } from "@/models/StackNexulAccess";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { formatRelativeTime } from "@/utils/TimeUtility";

const NOWHERE = "none";

const rights: { right: StackNexulRight; label: string; description: string }[] = [
  { right: "tickets:read", label: "Read tickets", description: "Every ticket of this project" },
  { right: "tickets:write", label: "File tickets", description: "New ones only, under the stack's name" },
  { right: "docs:read", label: "Read docs", description: "Every doc of this project you can read" },
  { right: "docs:thread", label: "Suggest doc edits", description: "A person accepts or declines each one" },
];

const tokenLine = ({ tokens, granted_by, giver_closed }: StackNexulAccess): string => {
  if (giver_closed) return `Stopped: ${granted_by || "whoever gave it"} has no active account. Change a switch to give it yourself.`;
  const given = granted_by ? `Given by ${granted_by}, and never more than they may do.` : "";
  if (tokens.length === 0) return `${given} The next deploy brings the first token.`;
  const used = tokens.flatMap((t) => t.last_used_at ?? []).sort().at(-1);
  return `${given} ${used ? `Last used ${formatRelativeTime(used)}.` : "Not used yet."}`;
};

interface StackNexulAccessCardProps {
  stack: Stack;
}

// Each switch saves at once and reaches a token already out; the last one off, or End access, ends it.
export const StackNexulAccessCard = ({ stack }: StackNexulAccessCardProps) => {
  const answer = useStackActions(stack);
  const gate = { permission: "stacks:write" as const, projectId: stack.project_id || undefined, answer: answer("stacks:write"), verb: "change this stack's Nexul access" };
  const action = useActionState(gate);
  const { data: access } = useFetchStackNexulAccess(stack.id);
  const save = useSaveStackNexulAccess(stack.id);
  const end = useEndStackNexulAccess(stack.id);
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: conversations } = useFetchConversations(workspaceId);
  const channels = (conversations ?? []).filter((c) => c.kind === "channel");
  const channel = access?.conversation_id ?? "";
  const unseen = channel !== "" && conversations !== undefined && !channels.some((c) => c.id === channel);
  const busy = !access || save.isPending || end.isPending;

  const give = (next: StackNexulRight[], conversationId = channel) => {
    if (next.length === 0) return end.mutate();
    save.mutate({ rights: next, conversation_id: conversationId });
  };
  const without = (right: StackNexulRight) => (access?.rights ?? []).filter((r) => r !== right);

  return (
    <SettingsCard
      id="nexul-access"
      title="Nexul access"
      icon={KeyRoundIcon}
      description={
        <>
          Each deploy puts a new token in <code className="font-mono text-foreground">{access?.variable ?? "NEXUL_STACK_TOKEN"}</code> and ends the one before it. It works in this project only.
          Whoever can deploy this stack can use it. Branch copies get none.
        </>
      }
      footer={
        access?.enabled && (
          <div className="flex flex-wrap items-center justify-between gap-3">
            <SettingsHint>{tokenLine(access)}</SettingsHint>
            <ActionButton {...gate} size="sm" variant="outline" disabled={busy} onClick={() => end.mutate()}>
              End access
            </ActionButton>
          </div>
        )
      }
    >
      <SettingsRows>
        {rights.map(({ right, label, description }) => (
          <SettingsRow key={right} label={label} description={description}>
            <ActionSwitch
              {...gate}
              checked={!!access?.rights.includes(right)}
              disabled={busy}
              onCheckedChange={(on) => give(on ? [...without(right), right] : without(right))}
              aria-label={label}
            />
          </SettingsRow>
        ))}
        <SettingsRow label="Post in a channel" description="As a bot with the stack's name; it mentions nobody" htmlFor="nexul-access-channel">
          <Select
            value={channel || NOWHERE}
            onValueChange={(id) => (id === NOWHERE ? give(without("channels:post"), "") : give([...without("channels:post"), "channels:post"], id))}
            disabled={busy || action.state !== "live"}
          >
            <SelectTrigger id="nexul-access-channel" className="w-full pointer-coarse:h-11">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NOWHERE}>Off</SelectItem>
              {unseen && <SelectItem value={channel}>A channel you can't see</SelectItem>}
              {channels.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  #{conversationLabel(c)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </SettingsRow>
      </SettingsRows>
    </SettingsCard>
  );
};
