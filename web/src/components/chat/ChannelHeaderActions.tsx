import { Settings } from "lucide-react";
import type { ReactNode } from "react";

import type { Conversation } from "@nexul/client-core/chat";
import { personLabel } from "@nexul/client-core/person";

import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { OverflowCount } from "@/components/OverflowCount";
import { PersonAvatar } from "@/components/PersonAvatar";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useChannelRowActions } from "@/hooks/useChannelRowActions";

const SHOWN_MEMBERS = 3;

const MemberStack = ({ channel, onOpen }: { channel: Conversation; onOpen: (() => void) | undefined }) => {
  const resolvePerson = usePersonLookup(channel.workspace_id);
  const ids = channel.participant_ids ?? [];
  const label = `${ids.length} ${ids.length === 1 ? "member" : "members"}`;
  const hidden = ids.slice(SHOWN_MEMBERS).map((id) => personLabel(resolvePerson(id)));
  return (
    <span className="flex h-7 items-center">
      <Tooltip>
        <TooltipTrigger asChild>
          <button
            type="button"
            onClick={onOpen}
            disabled={!onOpen}
            aria-label={label}
            className="hit-area flex h-7 items-center rounded-md px-1.5 text-muted-foreground transition-colors duration-150 ease-standard hover:bg-accent hover:text-foreground disabled:hover:bg-transparent"
          >
            <span className="flex -space-x-1">
              {ids.slice(0, SHOWN_MEMBERS).map((id) => (
                <PersonAvatar key={id} login={resolvePerson(id).login} name={resolvePerson(id).display_name} src={resolvePerson(id).avatar_url} className="size-5 ring-2 ring-panel" />
              ))}
            </span>
          </button>
        </TooltipTrigger>
        <TooltipContent>{label}</TooltipContent>
      </Tooltip>
      {hidden.length > 0 && <OverflowCount label={`${hidden.length} more ${hidden.length === 1 ? "member" : "members"}`} items={hidden} className="translate-y-px px-1 text-xs text-muted-foreground" />}
    </span>
  );
};

// A channel's way into what the sidebar row's menu already offers: its members (a private channel) and its settings.
export const ChannelHeaderActions = ({ channel, leading }: { channel: Conversation; leading?: ReactNode }) => {
  const { onSettings, settingsDialog } = useChannelRowActions(channel);
  return (
    <div className="-mr-1.5 ml-auto flex shrink-0 items-center gap-1">
      {leading}
      {channel.private && <MemberStack channel={channel} onOpen={onSettings} />}
      {onSettings && (
        <Tooltip>
          <TooltipTrigger asChild>
            <Button type="button" variant="ghost" size="icon" aria-label="Channel settings" className="size-7 text-muted-foreground hover:text-foreground" onClick={onSettings}>
              <Settings className="size-4" aria-hidden />
            </Button>
          </TooltipTrigger>
          <TooltipContent>Channel settings</TooltipContent>
        </Tooltip>
      )}
      {settingsDialog}
    </div>
  );
};
