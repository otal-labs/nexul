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
}

// What the campaign does to the stacks failing its rule now, and how many it can't file for.
const campaignText = ({ enabled, failing, left_out }: Campaign) => {
  const filed = countLabel(failing - left_out, "stack", "stacks");
  const does = enabled
    ? `On: ${filed} failing this rule ${failing - left_out === 1 ? "has" : "have"} a ticket, and one that starts failing gets one.`
    : `Off. On files a ticket for ${filed} now, and for each one that starts failing. Nothing runs by itself.`;
  if (left_out === 0) return does;
  return `${does} ${countLabel(left_out, "stack is", "stacks are")} left out, because not everyone who reads this project's tickets can open ${left_out === 1 ? "it" : "them"}.`;
};

// Shown under the filters once they name a project and a rule.
export const CatalogCampaign = ({ projectId, rule }: CatalogCampaignProps) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: campaigns } = useFetchCampaigns(projectId);
  const { data: plays = [] } = useFetchAssignablePlays(workspaceId, projectId);
  const set = useSetCampaign(projectId);
  const current: Campaign = campaigns?.find((c) => c.rule === rule) ?? { rule, play_id: "", play: "", enabled: false, failing: 0, left_out: 0 };
  const disabled = !campaigns || set.isPending;
  const unlisted = current.play_id !== "" && !plays.some((p) => p.id === current.play_id);
  const label = SCORECARD_RULE_LABEL[rule].toLowerCase();

  return (
    <section aria-label="Campaign" className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-lg border border-border bg-card px-4 py-3">
      <div className="min-w-60 flex-1">
        <p className="text-sm font-medium text-foreground">{`Campaign: ${label}`}</p>
        <p className="text-xs text-muted-foreground">{campaigns && campaignText(current)}</p>
      </div>
      <Select value={current.play_id || NO_PLAY} onValueChange={(v) => set.mutate({ rule, play_id: v === NO_PLAY ? "" : v })} disabled={disabled}>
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
        onCheckedChange={(enabled) => set.mutate({ rule, enabled })}
        aria-label={`Campaign for ${label}`}
      />
    </section>
  );
};
