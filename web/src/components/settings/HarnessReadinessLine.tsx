import { useHarnessReadiness, useListRunnableComputers } from "@/hooks/PairingHooks";
import { passOverLines } from "@/models/Pairing";
import { sharedComputerName } from "@/models/SharedComputer";

const CHATS = "Chats outside a project";

// Where a chat outside any project would start right now; a project's runs are each computer's own line below.
export const HarnessReadinessLine = () => {
  const readiness = useHarnessReadiness();
  const { data: computers } = useListRunnableComputers();
  if (!readiness) return null;

  const ready = readiness.state === "ready";
  const computer = computers?.find((c) => c.id === readiness.computerId);
  const computerName = computer && sharedComputerName(computer);
  const passes = readiness.state === "no_computer_ready" ? (readiness.passedOver ?? []) : [];
  return (
    <p className="text-xs">
      {ready && `${CHATS} start on ${computerName ?? "your first computer"}.`}
      {readiness.state === "offline" && (
        <span className="text-muted-foreground">
          {CHATS} wait for T3 Code on {computerName ?? "your first computer"}.
        </span>
      )}
      {readiness.state === "no_computer_ready" && (
        <span className="text-muted-foreground">
          {CHATS} can't start{passes.length > 0 && `: ${passOverLines(passes)}`}.
        </span>
      )}
      {readiness.state !== "ready" && readiness.state !== "no_computer_ready" && readiness.state !== "offline" && <span className="text-muted-foreground">{readiness.message}</span>}
    </p>
  );
};
