import { useState } from "react";
import { PlusIcon } from "lucide-react";

import type { ActionGate } from "@nexul/client-core/actionState";
import type { OwnerRule } from "@nexul/client-core/stackOwnership";

import { ActionButton } from "@/components/action/ActionButton";
import { StackOwnerPicker } from "@/components/stack/StackOwnerPicker";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

type RuleKind = "service" | "path";

interface StackOwnerRuleFormProps {
  projectId: string;
  gate: ActionGate;
  disabled: boolean;
  onAdd: (rule: OwnerRule) => void;
}

// A new rule goes last, so it wins over every rule above it that also matches.
export const StackOwnerRuleForm = ({ projectId, gate, disabled, onAdd }: StackOwnerRuleFormProps) => {
  const [kind, setKind] = useState<RuleKind>("service");
  const [match, setMatch] = useState("");
  const [owner, setOwner] = useState("");
  const ready = match.trim() !== "" && owner !== "";

  const add = () => {
    onAdd({ [kind]: match.trim(), owner });
    setMatch("");
  };

  return (
    <form
      className="flex flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (ready) add();
      }}
    >
      <Select value={kind} onValueChange={(next) => setKind(next as RuleKind)} disabled={disabled}>
        <SelectTrigger aria-label="Rule matches" className="h-8 w-28">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="service">Service</SelectItem>
          <SelectItem value="path">Path</SelectItem>
        </SelectContent>
      </Select>
      <Input
        aria-label={kind === "service" ? "Service name" : "Path pattern"}
        placeholder={kind === "service" ? "web" : "src/api/"}
        value={match}
        onChange={(e) => setMatch(e.target.value)}
        disabled={disabled}
        className="h-8 min-w-32 flex-1 font-mono text-xs"
      />
      <StackOwnerPicker projectId={projectId} value={owner} onChange={setOwner} disabled={disabled} aria-label="Rule owner" />
      <ActionButton {...gate} type="submit" size="sm" variant="outline" icon={PlusIcon} disabled={disabled || !ready}>
        Add rule
      </ActionButton>
    </form>
  );
};
