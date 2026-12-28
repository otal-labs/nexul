import type { ReactNode } from "react";

import { Checkbox } from "@/components/ui/checkbox";

interface PermissionCheckRowProps {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  children: ReactNode;
}

export const PermissionCheckRow = ({ checked, onCheckedChange, children }: PermissionCheckRowProps) => (
  <label className="flex cursor-pointer items-center gap-2 rounded-md px-2 py-1 text-sm hover:bg-accent">
    <Checkbox checked={checked} onCheckedChange={onCheckedChange} />
    {children}
  </label>
);
