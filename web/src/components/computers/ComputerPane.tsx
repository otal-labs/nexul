import { useState } from "react";

import { PaneHeader } from "@/components/computers/PaneHeader";
import { RunnerComputerPane } from "@/components/computers/RunnerComputerPane";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { MoveComputerDialog } from "@/components/pairing/MoveComputerDialog";
import { ComputerCommands } from "@/components/settings/ComputerCommands";
import { ComputerDetails } from "@/components/settings/ComputerDetails";
import { MoveNotice } from "@/components/settings/MoveNotice";
import { RowActionsMenu, type RowAction } from "@/components/settings/RowActionsMenu";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Button } from "@/components/ui/button";
import { useEnrollComputer, useListSharedComputers } from "@/hooks/ComputerHooks";
import { useFetchComputerSetup } from "@/hooks/ComputerSetupHooks";
import { useDeleteComputer, useFetchPresence, useListComputers, useSetInOrder } from "@/hooks/PairingHooks";
import { useComputerMoves } from "@/hooks/useComputerMoves";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { addedWithRunner, runnerPresence } from "@/models/ComputerChecks";
import type { Computer } from "@/models/Pairing";
import { ComputerPermission, runsAgents, sharedComputerAbilities } from "@/models/SharedComputer";

// A computer paired before the Nexul app: its name, what to do, and its kept details.
const LegacyComputerPane = ({ computer, onMove }: { computer: Computer; onMove: () => void }) => {
  const { data: setup } = useFetchComputerSetup(computer.id);
  const remove = useDeleteComputer();
  const { open: confirm } = useConfirmationDialog();
  const moveActions = useComputerMoves(computer.id);

  const removeComputer = async () => {
    const ok = await confirm({
      title: `Remove ${computer.name}?`,
      message: "Its project links and setup go with it. Add it again with the Nexul app to bring it back.",
      confirmLabel: "Remove computer",
    });
    if (ok) remove.mutate(computer);
  };
  const actions: RowAction[] = [...moveActions, { label: "Remove", destructive: true, onSelect: () => void removeComputer() }];

  return (
    <div className="space-y-6">
      <PaneHeader title={computer.name} mono meta={<MoveNotice computer={computer} onMove={onMove} />} actions={<RowActionsMenu subject={computer.name} actions={actions} />} />
      <ComputerDetails computer={computer} setup={setup} />
    </div>
  );
};

// The move dialog lives here, so the pane turning into the app's pane as a move lands never closes it.
const OwnComputerPane = ({ computer }: { computer: Computer }) => {
  const presence = useFetchPresence();
  const [moving, setMoving] = useState(false);
  const enroll = useEnrollComputer();
  const startMove = () => {
    setMoving(true);
    if (!computer.runner) enroll.mutate(computer.id);
  };
  const endMove = () => {
    setMoving(false);
    enroll.reset();
  };

  return (
    <div>
      {addedWithRunner(computer) && <RunnerComputerPane computer={computer} presence={presence.data?.[computer.id]} />}
      {!addedWithRunner(computer) && <LegacyComputerPane computer={computer} onMove={startMove} />}
      <MoveComputerDialog computer={computer} open={moving} enroll={enroll} onClose={endMove} />
    </div>
  );
};

// Someone else's computer: whether it is online and what its owner allows, never their setup.
const SharedComputerPane = ({ computer }: { computer: Computer }) => {
  const presence = runnerPresence(computer.runner);
  const shared = computer.shared;
  const setInOrder = useSetInOrder(computer.id);
  const inOrder = !!shared?.in_order;

  return (
    <div className="space-y-6">
      <PaneHeader
        mono
        title={shared ? `${shared.owner_name}'s ${computer.name}` : computer.name}
        meta={
          <SettingsStatus tone={presence.tone} detail={shared && sharedComputerAbilities(shared)}>
            {presence.text}
          </SettingsStatus>
        }
        actions={
          runsAgents(computer) && (
            <Button type="button" variant="outline" size="sm" loading={setInOrder.isPending} onClick={() => setInOrder.mutate(!inOrder)}>
              {inOrder ? "Remove from your order" : "Add to your order"}
            </Button>
          )
        }
      />
      {shared?.permissions.includes(ComputerPermission.RunCommands) && (
        <dl className="@container">
          <ComputerCommands computer={computer} />
        </dl>
      )}
    </div>
  );
};

// Yours or shared with you: both come from the one computers read the list made.
export const ComputerPane = ({ computerId }: { computerId: string }) => {
  const { data: own, error, isPending } = useListComputers();
  const { data: shared } = useListSharedComputers();
  const mine = own?.find((c) => c.id === computerId);
  const theirs = shared?.find((c) => c.id === computerId);

  return (
    <div>
      {isPending && <LoadingDisplay label="Loading computers…" />}
      {error && <ErrorDisplay error={error} title="Couldn't load computers." />}
      {mine && <OwnComputerPane computer={mine} />}
      {theirs && <SharedComputerPane computer={theirs} />}
      {own && shared && !mine && !theirs && <NoDataDisplay message="That computer isn't here" />}
    </div>
  );
};
