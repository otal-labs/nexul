import { useCallback, useState } from "react";

import { Button } from "@/components/ui/button";
import { DialogFooter } from "@/components/ui/dialog";
import { Textarea } from "@/components/ui/textarea";
import { microheaderClass } from "@/components/Microheader";
import { HarnessPickerPill, type HarnessPick, type OwnModel } from "@/components/play/HarnessPickerPill";
import { AttemptsPickSection } from "@/components/play/AttemptsPickSection";
import { MemoryPickSection } from "@/components/play/MemoryPickSection";
import { PlayRunInputsSection } from "@/components/play/PlayRunInputsSection";
import { RunWhereForm, RunWhereSection, type RunWhere } from "@/components/play/RunWhereSection";
import { SetupRefusalLink } from "@/components/pairing/SetupRefusalLink";
import { useRunAttempts } from "@/hooks/AttemptHooks";
import { useFetchHarnessProjects } from "@/hooks/PairingHooks";
import { useRunPlay } from "@/hooks/TrailHooks";
import { useConfirmBlockedRun } from "@/hooks/useConfirmBlockedRun";
import type { Memory } from "@/models/Memory";
import { isNeedsLocationRefusal, type PassOver, setupRefusalComputerId } from "@/models/Pairing";
import { initialInputValues, missingInput } from "@nexul/client-core/plays";
import type { Play, PlayType } from "@/models/Play";
import type { LatestChoices } from "@/models/Trail";
import { errorMessage } from "@/api/client";

interface PlayRunErrorProps {
  error: unknown;
}

// Why a press was refused, with the way to fix it when the refusal names a computer to set up.
const PlayRunError = ({ error }: PlayRunErrorProps) => {
  const setupComputerId = setupRefusalComputerId(error);
  return (
    <div role="alert" className="space-y-2">
      <p className="text-sm text-destructive">{errorMessage(error)}</p>
      {setupComputerId && <SetupRefusalLink computerId={setupComputerId} />}
    </div>
  );
};

const ownModel = ({ model }: Play): OwnModel | undefined =>
  model && { provider: model.provider, model: model.model, model_options: model.options ?? [] };

interface PlayRunFormProps {
  play: Play;
  projectId: string;
  targetType: PlayType;
  targetId: string;
  deployId?: string | undefined;
  // Undefined when the person cannot read the project's memories: the pickers are left out and none are chosen.
  memories: Memory[] | undefined;
  choices: LatestChoices;
  resolvedHarness: HarnessPick;
  // Where the run would land now and the computers it would pass over; mustPick when none of them has the project.
  where: RunWhere;
  passedOver: PassOver[];
  // Why the play's own model can't run, while another could.
  ownRefusal: string | undefined;
  mustPick: boolean;
  instructions: string;
  askWhere: boolean;
  onDone: () => void;
}

// Mounted once per open, so the seed from the caller's latest trail needs no effect.
export const PlayRunForm = ({
  play,
  projectId,
  targetType,
  targetId,
  deployId,
  memories,
  choices,
  resolvedHarness,
  where: seedWhere,
  passedOver,
  ownRefusal,
  mustPick,
  instructions: seedInstructions,
  askWhere,
  onDone,
}: PlayRunFormProps) => {
  const runPlay = useRunPlay();
  const runAttempts = useRunAttempts();
  const [attempts, setAttempts] = useState(1);
  // Only a play that can open a pull request leaves something to compare.
  const offersAttempts = targetType === "ticket" && (play.toolset ?? "full") === "full";
  const confirmBlocked = useConfirmBlockedRun(targetType, targetId);
  const [selected, setSelected] = useState<string[]>(() =>
    choices.memory_ids.filter((id) => memories?.some((m) => m.id === id && !m.always_included)),
  );
  const [instructions, setInstructions] = useState(seedInstructions);
  const inputs = play.inputs ?? [];
  const [inputValues, setInputValues] = useState(() => initialInputValues(inputs));
  const [where, setWhere] = useState<RunWhere>(seedWhere);
  const [changing, setChanging] = useState(askWhere);
  const own = ownModel(play);
  // The play's own model comes first, then the one last picked on this computer for this play, else the resolved one.
  const [harness, setHarness] = useState<HarnessPick>(() => {
    if (own) return { computer_id: seedWhere.computer_id, ...own };
    return choices.computer_id === seedWhere.computer_id && choices.computer_id !== ""
      ? { computer_id: choices.computer_id, provider: choices.provider, model: choices.model, model_options: choices.model_options ?? [] }
      : { ...resolvedHarness, computer_id: seedWhere.computer_id };
  });
  const asking = mustPick || changing || isNeedsLocationRefusal(runPlay.error);
  // Shares RunWhereSection's cache, so this adds no request.
  const projectsLoading = useFetchHarnessProjects(where.computer_id).isPending && where.computer_id !== "";
  const whereUnready = projectsLoading || (asking && (where.computer_id === "" || where.harness_project_id === ""));

  // Another computer has its own providers, so the model goes back to the play's, else that computer's defaults.
  const pickWhere = useCallback(
    (next: RunWhere) => {
      setWhere(next);
      setHarness((current) =>
        current.computer_id === next.computer_id
          ? current
          : { computer_id: next.computer_id, ...(ownModel(play) ?? { provider: "", model: "", model_options: [] }) },
      );
    },
    [play],
  );
  // Naming no model is asking for the play's, so the pill shows it.
  const pickHarness = useCallback(
    (next: HarnessPick) => setHarness(next.provider === "" && next.model === "" ? { ...next, ...ownModel(play) } : next),
    [play],
  );
  const error = attempts > 1 ? runAttempts.error : runPlay.error;
  const regular = memories?.filter((m) => !m.footer);
  const footers = memories?.filter((m) => m.footer);

  const toggle = (id: string) =>
    setSelected((current) => (current.includes(id) ? current.filter((m) => m !== id) : [...current, id]));

  const submit = async () => {
    if (!(await confirmBlocked(play.label))) return;
    const input = {
      target_type: targetType,
      target_id: targetId,
      memory_ids: selected,
      custom_instructions: instructions,
      ...(asking && { computer_id: where.computer_id, harness_project_id: where.harness_project_id }),
      provider: harness.provider,
      model: harness.model,
      model_options: harness.model_options,
      ...(deployId && { deploy_id: deployId }),
      ...(inputs.length > 0 && { inputs: inputValues }),
    };
    if (attempts > 1) {
      runAttempts.mutate({ playId: play.id, input, attempts }, { onSuccess: onDone });
      return;
    }
    runPlay.mutate({ playId: play.id, input }, { onSuccess: onDone });
  };

  return (
    <>
      {inputs.length > 0 && (
        <PlayRunInputsSection
          inputs={inputs}
          values={inputValues}
          onChange={(name, value) => setInputValues((current) => ({ ...current, [name]: value }))}
        />
      )}

      {regular && (
        <MemoryPickSection
          title="Main"
          emptyMessage="No memories in this project yet."
          memories={regular}
          selected={selected}
          onToggle={toggle}
        />
      )}

      <section className="space-y-2">
        <h3 className={microheaderClass}>Instructions for this run</h3>
        <Textarea
          rows={3}
          aria-label="Instructions for this run"
          placeholder="Optional. These override the play's own instructions."
          value={instructions}
          onChange={(e) => setInstructions(e.target.value)}
        />
      </section>

      {footers && (
        <MemoryPickSection
          title="Footer"
          emptyMessage="No footer memories. Move a memory to the Footer folder to conclude runs with it."
          memories={footers}
          selected={selected}
          onToggle={toggle}
        />
      )}

      <RunWhereSection
        value={where}
        passedOver={passedOver}
        asking={asking}
        mustPick={mustPick}
        onChangeRequested={() => setChanging(true)}
      >
        <RunWhereForm value={where} projectId={projectId} onChange={pickWhere} />
      </RunWhereSection>

      {offersAttempts && <AttemptsPickSection value={attempts} onChange={setAttempts} />}

      {error && <PlayRunError error={error} />}

      <div className="flex justify-start">
        <HarnessPickerPill value={harness} onChange={pickHarness} own={own} ownRefusal={ownRefusal} />
      </div>

      <DialogFooter className="gap-2 sm:gap-0">
        <Button variant="ghost" onClick={onDone}>
          Cancel
        </Button>
        <Button onClick={() => void submit()} loading={runPlay.isPending || runAttempts.isPending} disabled={whereUnready || !!missingInput(inputs, inputValues)}>
          {attempts > 1 ? `Run ${attempts} attempts` : `Run ${play.label}`}
        </Button>
      </DialogFooter>
    </>
  );
};
