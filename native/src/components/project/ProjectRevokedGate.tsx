import type { ReactNode } from "react";

import { ProjectRevokedState } from "@/components/project/ProjectRevokedState";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { useRevokedProject } from "@/hooks/ProjectHooks";

interface ProjectRevokedGateProps {
  projectId: string | undefined;
  children: ReactNode;
}

// Wraps a whole pushed screen: in place of its own header and content, a way back and why it went.
export const ProjectRevokedGate = ({ projectId, children }: ProjectRevokedGateProps) => {
  const revoked = useRevokedProject(projectId);
  return (
    <>
      {revoked && (
        <Screen title="No access">
          <ScreenFill>
            <ProjectRevokedState />
          </ScreenFill>
        </Screen>
      )}
      {!revoked && children}
    </>
  );
};
