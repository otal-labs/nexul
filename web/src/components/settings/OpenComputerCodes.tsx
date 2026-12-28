import { EnterList } from "@/components/EnterList";
import { Microheader } from "@/components/Microheader";
import { OpenEnrollmentRow } from "@/components/runner/OpenEnrollmentRow";
import { useListComputers } from "@/hooks/PairingHooks";
import { useOpenEnrollments } from "@/hooks/RunnerHooks";

// The codes that add the viewer's own computers and nobody has used yet, each with Revoke. Absent while there are none:
// an unused code is rare, and the Add dialogs show a fresh one.
export const OpenComputerCodes = () => {
  const { data: codes } = useOpenEnrollments(true);
  const { data: computers } = useListComputers();
  if (!codes || codes.length === 0) return null;
  return (
    <section className="space-y-2">
      <Microheader>Unused computer codes</Microheader>
      <EnterList className="divide-y divide-border overflow-hidden rounded-md border">
        {codes.map((code) => (
          <OpenEnrollmentRow key={code.id} code={code} label={computers?.find((c) => c.id === code.computer_id)?.name ?? "A computer"} />
        ))}
      </EnterList>
    </section>
  );
};
