import { useState } from "react";
import { CheckIcon, ChevronDownIcon, UsersIcon } from "lucide-react";

import type { RoleRota } from "@nexul/client-core/stackOwnership";

import { PersonPickerList } from "@/components/ticket/PersonPickerList";
import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useFetchWorkspaceRoles } from "@/hooks/RoleHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// A member by login, a role by id, or neither for no one.
export interface StackOwner {
  owner: string;
  role: string;
}

interface StackOwnerPickerProps {
  id?: string;
  projectId: string;
  value: StackOwner;
  // The roles the ownership names, so a role in use reads by its name before the workspace's list has loaded.
  rotas?: RoleRota[] | undefined;
  onChange: (owner: StackOwner) => void;
  disabled?: boolean;
  "aria-label": string;
}

// A member of the stack's project, as a ticket's developer is picked, or a role whose holders take a week each.
export const StackOwnerPicker = ({ id, projectId, value, rotas, onChange, disabled, "aria-label": label }: StackOwnerPickerProps) => {
  const [open, setOpen] = useState(false);
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: roles } = useFetchWorkspaceRoles(workspaceId);
  const roleName = (rotas ?? roles)?.find((r) => r.id === value.role)?.name;
  const pick = (next: StackOwner) => {
    setOpen(false);
    onChange(next);
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button id={id} variant="outline" size="sm" disabled={disabled} aria-label={label} className="min-w-32 justify-between">
          <span className="truncate">{value.role ? roleName || "Deleted role" : value.owner || "No one"}</span>
          <ChevronDownIcon aria-hidden className="text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-60 p-1.5">
        <PersonPickerList projectId={projectId} {...(!value.role && { selected: value.owner })} onSelect={(owner) => pick({ owner, role: "" })} />
        {!!roles?.length && (
          <div role="group" aria-label="Roles" className="mt-1.5 flex max-h-40 flex-col gap-0.5 overflow-y-auto border-t border-border pt-1.5">
            <p className="px-2.5 py-1 text-xs text-muted-foreground">A role, a week each</p>
            {roles.map((r) => (
              <button key={r.id} type="button" aria-pressed={r.id === value.role} className={menuItemClass} onClick={() => pick({ owner: "", role: r.id })}>
                <UsersIcon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
                <span title={r.name} className="min-w-0 truncate">{r.name}</span>
                {r.id === value.role && <CheckIcon aria-hidden className="ml-auto size-3.5 shrink-0" />}
              </button>
            ))}
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
};
