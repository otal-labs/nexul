import { useFetchMachines } from "@/hooks/MachineHooks";

interface MachineDiskMarkProps {
  name: string;
}

// Beside a machine's name on the canvas: a dot and words while its disk is over the rule, nothing otherwise.
export const MachineDiskMark = ({ name }: MachineDiskMarkProps) => {
  const { data: machines } = useFetchMachines();
  const since = machines?.find((m) => m.name === name)?.disk_alert_since;
  return (
    <>
      {since && (
        <span className="inline-flex items-center gap-1 font-sans">
          <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-warning-mark" />
          disk alert
        </span>
      )}
    </>
  );
};
