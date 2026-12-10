import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { MachineHealth } from "@/components/runner/MachineHealth";
import { useFetchMachineMetrics } from "@/hooks/MachineHooks";
import type { Machine } from "@/models/Runner";

interface MachineHealthRowProps {
  machine: Machine;
}

// The machine's first row under its band, stepped in like its runners; mounted only while the machine is unfolded.
export const MachineHealthRow = ({ machine }: MachineHealthRowProps) => {
  const { data, error, isPending } = useFetchMachineMetrics(machine.id);
  return (
    <li className="py-3 pr-4 pl-11">
      {isPending && <LoadingDisplay className="p-3" />}
      {error && <ErrorDisplay error={error} title="Couldn't load disk and memory." />}
      {data && <MachineHealth machine={machine} metrics={data} />}
    </li>
  );
};
