import { CAMPAIGN_RULES, type CatalogFilter, type CatalogHealth, type ScorecardRule } from "@nexul/client-core/catalog";
import { useSearchParams } from "react-router";

import { CatalogCampaign } from "@/components/catalog/CatalogCampaign";
import { CatalogFilterBar } from "@/components/catalog/CatalogFilterBar";
import { CatalogTable } from "@/components/catalog/CatalogTable";
import { Container } from "@/components/Container";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchCatalog } from "@/hooks/StackHooks";
import { useWorkspaceCrumb } from "@/hooks/useCrumbs";
import { countLabel } from "@/utils/CountUtility";

const PARAM: Record<keyof CatalogFilter, string> = { query: "q", projectId: "project", health: "health", failing: "failing" };

// The service catalog: every stack the viewer reads, its owner, state and scorecard; filters live in the URL so a view is a link.
export const CatalogPage = () => {
  const workspaceCrumb = useWorkspaceCrumb();
  const [params, setParams] = useSearchParams();
  const { data: projects = [] } = useFetchProjects();
  const filter: CatalogFilter = {
    query: params.get(PARAM.query) ?? "",
    projectId: params.get(PARAM.projectId) ?? "",
    health: (params.get(PARAM.health) ?? "") as CatalogHealth | "",
    failing: (params.get(PARAM.failing) ?? "") as ScorecardRule | "",
  };
  const catalog = useFetchCatalog(filter);
  const setFilter = (key: keyof CatalogFilter, value: string) =>
    setParams(
      (prev) => {
        if (value) prev.set(PARAM[key], value);
        if (!value) prev.delete(PARAM[key]);
        return prev;
      },
      { replace: true },
    );
  const entries = catalog.data?.pages.flatMap((p) => p.items) ?? [];
  const last = catalog.data?.pages.at(-1);
  const filtered = Object.values(filter).some(Boolean);

  return (
    <Container className="space-y-6 py-8">
      <PageHeader
        crumbs={[workspaceCrumb]}
        title="Catalog"
        meta={last && <span>{`${countLabel(last.total, "stack", "stacks")} · ${last.passing} pass every rule`}</span>}
      />
      <CatalogFilterBar filter={filter} projects={projects} onChange={setFilter} />
      {filter.projectId && filter.failing && CAMPAIGN_RULES.includes(filter.failing) && (
        <CatalogCampaign projectId={filter.projectId} rule={filter.failing} failing={filter.query || filter.health ? undefined : last?.total} />
      )}
      {catalog.isPending && <LoadingDisplay />}
      {catalog.error && <ErrorDisplay error={catalog.error} title="Couldn't load the catalog." />}
      {last && entries.length === 0 && <NoDataDisplay message={filtered ? "No stack matches these filters." : "No stacks you can read yet."} />}
      {entries.length > 0 && (
        <div className="overflow-x-auto">
          <CatalogTable entries={entries} projectNames={new Map(projects.map((p) => [p.id, p.name]))} />
        </div>
      )}
      {catalog.hasNextPage && (
        <Button type="button" variant="ghost" size="sm" className="text-muted-foreground" loading={catalog.isFetchingNextPage} onClick={() => void catalog.fetchNextPage()}>
          Show more
        </Button>
      )}
    </Container>
  );
};
