import { useState } from "react";
import { Controller } from "react-hook-form";

import { nameMax } from "@nexul/client-core/textLimits";

import { ActionInlineEdit } from "@/components/action/ActionInlineEdit";
import { Input } from "@/components/ui/input";
import { isComposing } from "@/lib/composing";
import { cn } from "@/lib/utils";
import { useEntityActions } from "@/hooks/useEntityActions";
import { useOneAtATime } from "@/hooks/useOneAtATime";
import { useRecordForm } from "@/hooks/useRecordForm";
import type { Project } from "@/models/Project";

interface ProjectNameProps {
  project: Project;
  onRename: (name: string) => Promise<unknown>;
  className?: string;
}

export const ProjectName = ({ project, onRename, className }: ProjectNameProps) => {
  const [editing, setEditing] = useState(false);
  const answer = useEntityActions("project", project.id);
  const form = useRecordForm<{ name: string }>({ values: { name: project.name } });

  // Enter saves, and so does the blur that follows it.
  const saveRename = useOneAtATime(
    form.handleSubmit(async ({ name }) => {
      const trimmed = name.trim();
      if (trimmed && trimmed !== project.name) {
        await onRename(trimmed);
      }
      setEditing(false);
    }),
  );

  return (
    <>
      {editing && (
        <Controller
          control={form.control}
          name="name"
          render={({ field }) => (
            <Input
              id="project-name"
              className="flex-1"
              aria-label="Project name"
              maxLength={nameMax}
              autoFocus
              {...field}
              onBlur={() => void saveRename()}
              onKeyDown={(event) => {
                if (event.key === "Enter" && !isComposing(event)) void saveRename();
                if (event.key === "Escape") {
                  form.reset({ name: project.name });
                  setEditing(false);
                }
              }}
            />
          )}
        />
      )}
      {!editing && (
        <ActionInlineEdit
          permission="projects:write"
          verb="rename projects"
          projectId={project.id}
          answer={answer("projects:write")}
          label="Rename project"
          onEdit={() => {
            form.reset({ name: project.name });
            setEditing(true);
          }}
          className={cn("flex-1 font-medium", className)}
        >
          {project.name}
        </ActionInlineEdit>
      )}
    </>
  );
};
