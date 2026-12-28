import { closestCenter, DndContext, type DragEndEvent } from "@dnd-kit/core";
import { arrayMove, SortableContext, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { useFormContext, useWatch } from "react-hook-form";

import { AddComputerRow } from "@/components/settings/AddComputerRow";
import { ProjectComputerRow } from "@/components/settings/ProjectComputerRow";
import type { RowControls } from "@/components/settings/RankedComputerRow";
import { RunSettingField } from "@/components/settings/RunSettingField";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useListComputers } from "@/hooks/PairingHooks";
import { useFetchProjectRepos } from "@/hooks/ProjectHooks";
import { useRowSortSensors } from "@/hooks/useRowSortSensors";
import type { ProjectLinkFormData } from "@/models/Pairing";
import { projectRemotes, repoCheckouts, withCheckout } from "@/models/ProjectCheckout";

const YOUR_ORDER = "yours";
const CUSTOM = "custom";

interface ProjectComputersFieldProps {
  projectId: string;
  projectName: string;
}

// The computers a project's runs try, ranked: the person's order, or the project's own list in its own order, each with
// the checkout a run in each of the project's repositories would use there (ADR 0165, ADR 0204). The project's own list
// is dragged into order, with an Add row at its end.
export const ProjectComputersField = ({ projectId, projectName }: ProjectComputersFieldProps) => {
  const { control, setValue } = useFormContext<ProjectLinkFormData>();
  // Empty follows the person's order; otherwise the computers in the order a run tries them.
  const ids = useWatch({ control, name: "computers" });
  const checkouts = useWatch({ control, name: "checkouts" });
  const { data: own = [] } = useListComputers();
  const can = useAreaAccess(projectId);
  const readsRepos = !!can?.("projects");
  const { data: repos = [] } = useFetchProjectRepos(readsRepos ? projectId : undefined);
  const remotes = projectRemotes(repos);
  const dirty = { shouldDirty: true };
  const sensors = useRowSortSensors();
  const custom = ids.length > 0;
  const listed = custom ? ids : own.map((c) => c.id);
  const rest = own.filter((c) => !ids.includes(c.id));

  const rank = (next: string[]) => setValue("computers", next, dirty);
  const controlsFor = (id: string): RowControls => ({
    sortable: custom && ids.length > 1,
    onRemove: custom && ids.length > 1 ? () => rank(ids.filter((x) => x !== id)) : undefined,
  });
  const onDragEnd = ({ active, over }: DragEndEvent) => {
    if (over && active.id !== over.id) rank(arrayMove(ids, ids.indexOf(String(active.id)), ids.indexOf(String(over.id))));
  };

  // The list starts at the field column, in line with the controls under it.
  return (
    <RunSettingField label="Computers">
      <div className="min-w-0">
        <ToggleGroup
          type="single"
          variant="segmented"
          size="sm"
          value={custom ? CUSTOM : YOUR_ORDER}
          // Radix reports "" when the chosen item is clicked again; keep the current choice.
          onValueChange={(v) => v && rank(v === CUSTOM ? own.map((c) => c.id) : [])}
          aria-label="Computers for this project"
          className="justify-self-start"
        >
          <ToggleGroupItem value={YOUR_ORDER}>Your order</ToggleGroupItem>
          <ToggleGroupItem value={CUSTOM}>Only these</ToggleGroupItem>
        </ToggleGroup>
        <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
          <SortableContext items={listed} strategy={verticalListSortingStrategy}>
            <ul aria-label="This project's computers" className="divide-y divide-border rounded-md border border-border bg-card mt-1">
              {listed.map((id, index) => {
                const computer = own.find((c) => c.id === id);
                return (
                  computer && (
                    <ProjectComputerRow
                      key={id}
                      projectId={projectId}
                      projectName={projectName}
                      computer={computer}
                      rank={index + 1}
                      checkouts={readsRepos ? repoCheckouts(computer, checkouts, remotes) : []}
                      controls={controlsFor(id)}
                      onPick={(repository, harnessProjectId) =>
                        setValue("checkouts", withCheckout(checkouts, computer.id, repository, harnessProjectId), dirty)
                      }
                    />
                  )
                );
              })}
              {custom && rest.length > 0 && <AddComputerRow computers={rest} onAdd={(id) => rank([...ids, id])} />}
            </ul>
          </SortableContext>
        </DndContext>
        {can && !readsRepos && <p className="mt-1.5 text-xs text-muted-foreground">Your role can't see this project's repositories.</p>}
      </div>
    </RunSettingField>
  );
};
