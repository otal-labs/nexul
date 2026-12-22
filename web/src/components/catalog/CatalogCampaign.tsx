import { SCORECARD_RULE_LABEL, type Campaign, type ScorecardRule } from "@nexul/client-core/catalog";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFetchCampaigns, useSetCampaign } from "@/hooks/CampaignHooks";
import { useFetchAssignablePlays } from "@/hooks/PlayHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { countLabel } from "@/utils/CountUtility";

const NO_PLAY = "none";

interface CatalogCampaignProps {
  projectId: string;
  rule: ScorecardRule;
  // How many of the project's stacks fail the rule now, undefined while other filters narrow the list.
  failing: number | undefined;
}

// Shown under the filters once they name a project and a rule: the campaign is over exactly those stacks.
export const CatalogCampaign = ({ projectId, rule, failing }: CatalogCampaignProps) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: campaigns } = useFetchCampaigns(projectId);
  const { data: plays = [] } = useFetchAssignablePlays(workspaceId, projectId);
  const set = useSetCampaign(projectId);
  const current: Campaign = campaigns?.find((c) => c.rule === rule) ?? { rule, play_id: "", play: "", enabled: false };
  const disabled = !campaigns || set.isPending;
  const save = (change: Partial<Campaign>) => set.mutate({ rule, play_id: current.play_id, enabled: current.enabled, ...change });
  const unlisted = current.play_id !== "" && !plays.some((p) => p.id === current.play_id);
  const label = SCORECARD_RULE_LABEL[rule].toLowerCase();

  return (
    <section aria-label="Campaign" className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-lg border border-border bg-card px-4 py-3">
      <div className="min-w-60 flex-1">
        <p className="text-sm font-medium text-foreground">{`Campaign: ${label}`}</p>
        <p className="text-xs text-muted-foreground">
          {current.enabled
            ? "On: each of these stacks has a ticket, and one that starts failing gets one."
            : `Off. On files a ticket ${failing === undefined ? "for each stack failing this rule" : `for ${countLabel(failing, "stack", "stacks")} now`}, and for each one that starts failing. Nothing runs by itself.`}
        </p>
      </div>
      <Select value={current.play_id || NO_PLAY} onValueChange={(v) => save({ play_id: v === NO_PLAY ? "" : v })} disabled={disabled}>
        <SelectTrigger aria-label="Play the tickets name" className="h-9 w-auto min-w-40">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={NO_PLAY}>No play</SelectItem>
          {unlisted && <SelectItem value={current.play_id}>{current.play || "A play you can't use"}</SelectItem>}
          {plays.map((p) => (
            <SelectItem key={p.id} value={p.id}>
              {p.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <ActionSwitch
        permission="stacks:write"
        projectId={projectId}
        verb="run a campaign"
        checked={current.enabled}
        disabled={disabled}
        onCheckedChange={(enabled) => save({ enabled })}
        aria-label={`Campaign for ${label}`}
      />
    </section>
  );
};
