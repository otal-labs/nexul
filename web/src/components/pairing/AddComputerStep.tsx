import { AGENT_LINE_HINT, AGENT_LINE_TITLE } from "@nexul/client-core/addComputer";

import { CommandRow } from "@/components/pairing/CommandRow";
import { CommandSnippet } from "@/components/pairing/CommandSnippet";
import { ComputerChecks } from "@/components/pairing/ComputerChecks";
import { ConnectionPanel } from "@/components/pairing/ConnectionPanel";
import type { Computer, ComputerEnrollment } from "@/models/Pairing";
import { formatClockTime } from "@/utils/TimeUtility";
import { computerCommands, PAIRING_GUIDE } from "@nexul/client-core/installCommands";

interface AddComputerStepProps {
  enrollment: ComputerEnrollment;
  // The computer as the list last read it, which every pushed frame refreshes.
  computer: Computer;
}

// The command to run on the computer beside the three checks it turns green, in the order they happen.
export const AddComputerStep = ({ enrollment, computer }: AddComputerStepProps) => (
  <div className="@container">
    <div className="grid grid-cols-1 gap-5 @2xl:grid-cols-[minmax(0,1fr)_18rem]">
      <div className="min-w-0 space-y-3">
        <p className="text-sm text-muted-foreground">
          Run this in a terminal on the computer you're adding, from your own account. On Linux and macOS it asks for your password once, for{" "}
          <code className="font-mono text-xs text-foreground">sudo</code>, to install a background service, and installs everything for the
          account that typed <code className="font-mono text-xs text-foreground">sudo</code>, never for root. On Windows it needs no
          administrator and installs for you alone.
        </p>
        <CommandSnippet commands={computerCommands(enrollment.commands)} label="Install command" guide={PAIRING_GUIDE} />
        <p className="text-xs text-muted-foreground">
          It works once, until <span className="font-mono tabular-nums">{formatClockTime(enrollment.expires_at)}</span>. T3 Code is installed
          too when the computer has none.
        </p>
        {enrollment.agent_prompt && (
          <div className="min-w-0 space-y-2 pt-1">
            <p className="text-xs">
              <span className="font-medium text-foreground">{AGENT_LINE_TITLE}</span>
              <span className="text-muted-foreground"> · {AGENT_LINE_HINT}</span>
            </p>
            <CommandRow lines={[enrollment.agent_prompt]} ariaLabel="Line for an agent on the computer" copyLabel="line for your agent" quiet />
          </div>
        )}
      </div>
      <div className="min-w-0 space-y-3">
        <ConnectionPanel connected={computer.runner?.connected === true} hostname={computer.facts?.hostname ?? ""} />
        <ComputerChecks computer={computer} />
      </div>
    </div>
  </div>
);
