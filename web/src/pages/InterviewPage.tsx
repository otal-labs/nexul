import { useParams } from "react-router";

import { Container } from "@/components/Container";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectInterview } from "@/components/memory/ProjectInterview";
import { ProjectNotFound } from "@/components/project/ProjectNotFound";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { resolveProject } from "@/models/Project";

export const InterviewPage = () => {
  const { projectId: routeParam = "" } = useParams();
  const { data: projects, isPending, error } = useFetchProjects();
  const project = projects && resolveProject(projects, routeParam);

  return (
    <Container className="py-8">
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {projects && !project && <ProjectNotFound />}
      {project && <ProjectInterview project={project} />}
    </Container>
  );
};
