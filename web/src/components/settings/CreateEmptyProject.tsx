import { FolderPlus } from "lucide-react";
import { useState } from "react";

import { SettingsHint } from "@/components/settings/SettingsHint";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useCreateEmptyHarnessProject } from "@/hooks/PairingHooks";
import { useOneAtATime } from "@/hooks/useOneAtATime";
import { isComposing } from "@/lib/composing";

interface CreateEmptyProjectProps {
  computerId: string;
  onCreated: (harnessProjectId: string) => void;
}

// Not a form: the picker sits inside one, and a form cannot nest.
export const CreateEmptyProject = ({ computerId, onCreated }: CreateEmptyProjectProps) => {
  const [name, setName] = useState("");
  const create = useCreateEmptyHarnessProject(computerId);
  const submit = useOneAtATime(async () => {
    if (name.trim() === "") return;
    try {
      const project = await create.mutateAsync(name.trim());
      setName("");
      onCreated(project.id);
    } catch {
      // The hook toasts why; the name stays to try again.
    }
  });

  return (
    <div className="space-y-2">
      <SettingsHint>
        Nothing to clone here. An empty project makes a new folder beside the computer's other T3 projects.
      </SettingsHint>
      <div className="flex flex-wrap gap-2">
        <Input
          aria-label="Folder name"
          placeholder="e.g. my-notes"
          className="h-8 w-48"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== "Enter" || isComposing(e)) return;
            e.preventDefault();
            void submit();
          }}
        />
        <Button type="button" variant="outline" size="sm" disabled={name.trim() === ""} loading={create.isPending} onClick={() => void submit()}>
          <FolderPlus />
          Create empty project
        </Button>
      </div>
    </div>
  );
};
