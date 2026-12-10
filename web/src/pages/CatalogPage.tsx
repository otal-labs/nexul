import { useSearchParams } from "react-router";

import { CatalogFilterBar } from "@/components/catalog/CatalogFilterBar";
import { CatalogTable } from "@/components/catalog/CatalogTable";
import { Container } from "@/components/Container";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { PageHeader } from "@/components/PageHeader";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchCatalog } from "@/hooks/StackHooks";
import { useWorkspaceCrumb } from "@/hooks/useCrumbs";
import type { CatalogHealth, ScorecardRule } from "@/models/Catalog";
import { filterCatalog, type CatalogFilter } from "@/utils/CatalogUtility";

const PARAM: Record<keyof CatalogFilter, string> = { query: "q", projectId: "project", health: "health", failing: "failing" };

// The service catalog: every stack the viewer reads, its owner, state and scorecard; filters live in the URL so a view is a link.
export const CatalogPage = () => {
  const workspaceCrumb = useWorkspaceCrumb();
  const [params, setParams] = useSearchParams();
  const catalog = useFetchCatalog();
  const { data: projects = [] } = useFetchProjects();
  const filter: CatalogFilter = {
    query: params.get(PARAM.query) ?? "",
    projectId: params.get(PARAM.projectId) ?? "",
    health: (params.get(PARAM.health) ?? "") as CatalogHealth | "",
    failing: (params.get(PARAM.failing) ?? "") as ScorecardRule | "",
  };
  const setFilter = (key: keyof CatalogFilter, value: string) =>
    setParams(
      (prev) => {
        if (value) prev.set(PARAM[key], value);
        if (!value) prev.delete(PARAM[key]);
        return prev;
      },
      { replace: true },
    );
  const entries = catalog.data ?? [];
  const shown = filterCatalog(entries, filter);
  const full = entries.filter((e) => e.scorecard.failing.length === 0).length;

  return (
    <Container className="space-y-6 py-8">
      <PageHeader
        crumbs={[workspaceCrumb]}
        title="Catalog"
        meta={catalog.data && <span>{`${entries.length} stacks · ${full} pass every rule`}</span>}
      />
      <CatalogFilterBar filter={filter} projects={projects} onChange={setFilter} />
      {catalog.isPending && <LoadingDisplay />}
      {catalog.error && <ErrorDisplay error={catalog.error} title="Couldn't load the catalog." />}
      {catalog.data && entries.length === 0 && <NoDataDisplay message="No stacks you can read yet." />}
      {catalog.data && entries.length > 0 && shown.length === 0 && <NoDataDisplay message="No stack matches these filters." />}
      {shown.length > 0 && (
        <div className="overflow-x-auto">
          <CatalogTable entries={shown} projectNames={new Map(projects.map((p) => [p.id, p.name]))} />
        </div>
      )}
    </Container>
  );
};
