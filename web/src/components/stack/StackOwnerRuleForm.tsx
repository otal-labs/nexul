import { useState } from "react";
import { PlusIcon } from "lucide-react";

import type { ActionGate } from "@nexul/client-core/actionState";
import type { OwnerRule } from "@nexul/client-core/stackOwnership";

import { ActionButton } from "@/components/action/ActionButton";
import { StackOwnerPicker, type StackOwner } from "@/components/stack/StackOwnerPicker";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

type RuleKind = "service" | "path" | "team";

const NO_OWNER: StackOwner = { owner: "", role: "" };

const KINDS: Record<RuleKind, { label: string; placeholder: string }> = {
  service: { label: "Service name", placeholder: "web" },
  path: { label: "Path pattern", placeholder: "src/api/" },
  team: { label: "CODEOWNERS team", placeholder: "@acme/web" },
};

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
  const [owner, setOwner] = useState(NO_OWNER);
  const ready = match.trim() !== "" && (owner.owner !== "" || owner.role !== "");

  const add = () => {
    onAdd({ [kind]: match.trim(), ...(owner.role ? { role: owner.role } : { owner: owner.owner }) });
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
          <SelectItem value="team">Team</SelectItem>
        </SelectContent>
      </Select>
      <Input
        aria-label={KINDS[kind].label}
        placeholder={KINDS[kind].placeholder}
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
