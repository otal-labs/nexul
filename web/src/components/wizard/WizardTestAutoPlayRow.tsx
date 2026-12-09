import { useId } from "react";
import { FlaskConical } from "lucide-react";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { useFetchAutoPlays, useFetchWorkspacePlays, useUpdateAutoPlay } from "@/hooks/PlayHooks";
import { toRequest } from "@/models/AutoPlay";
import { TEST_WITH_AI_KEY } from "@/models/Play";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// Test with AI's seeded Testing auto play, offered where a project is set up because it ships off; it is workspace-wide.
export const WizardTestAutoPlayRow = () => {
  const id = useId();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchWorkspacePlays(workspaceId);
  const play = plays?.find((p) => p.builtin_key === TEST_WITH_AI_KEY);
  const { data: autoPlays } = useFetchAutoPlays(workspaceId, play?.id ?? "");
  const update = useUpdateAutoPlay(workspaceId, play?.id ?? "");
  const autoPlay = autoPlays?.find((a) => a.moment === "ticket.entered_stage" && a.moment_stage === "testing");
  if (!play?.enabled || !autoPlay) return null;

  return (
    <div className="flex items-start gap-2 border-t border-border pt-5">
      <FlaskConical className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden />
      <div className="min-w-0 flex-1 space-y-1">
        <p id={id} className="text-sm font-medium">
          Test tickets as they reach Testing
        </p>
        <p className="text-sm text-muted-foreground">
          {play.label} checks each one with no tester against its criteria and posts a screenshot. Applies to every project here.
        </p>
      </div>
      <ActionSwitch
        permission="autoplays:write"
        verb="switch auto plays on or off"
        checked={autoPlay.enabled}
        onCheckedChange={(enabled) => update.mutate({ id: autoPlay.id, input: { ...toRequest(autoPlay), enabled } })}
        aria-label="Test tickets as they reach Testing"
        labelledBy={id}
        className="mt-0.5"
      />
    </div>
  );
};
