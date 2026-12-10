import { ChevronDownIcon, FolderLockIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuLabel, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { projectsLabel } from "@/utils/TokenUtility";

interface PATProjectsMenuProps {
  // Names the token in the button's accessible label.
  name: string;
  selected: string[];
  onChange: (projectIds: string[]) => void;
  disabled?: boolean;
}

// The projects a token is held to, from this workspace's; a project picked in another workspace stays picked.
export const PATProjectsMenu = ({ name, selected, onChange, disabled }: PATProjectsMenuProps) => {
  const { data: projects } = useFetchProjects();
  const label = projectsLabel(selected.length);
  const toggle = (id: string) => onChange(selected.includes(id) ? selected.filter((p) => p !== id) : [...selected, id]);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="ghost" size="sm" className="gap-1 text-muted-foreground" aria-label={`Projects of ${name}: ${label}`}>
          <FolderLockIcon className="size-3.5" aria-hidden />
          {label}
          <ChevronDownIcon className="size-3.5" aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-80 w-64 overflow-y-auto">
        <DropdownMenuLabel className="text-xs font-normal text-muted-foreground">
          Picked, the token sees and changes only these projects, and works only with MCP. None picked reaches every project you can.
        </DropdownMenuLabel>
        {(projects ?? []).map((project) => (
          <DropdownMenuCheckboxItem
            key={project.id}
            checked={selected.includes(project.id)}
            disabled={disabled}
            onCheckedChange={() => toggle(project.id)}
            // Stays open, so several projects change in one visit.
            onSelect={(event) => event.preventDefault()}
            className="text-sm"
          >
            <span className="truncate">{project.name}</span>
          </DropdownMenuCheckboxItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
};
