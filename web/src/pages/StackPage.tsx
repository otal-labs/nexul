import { useParams } from "react-router";

import { Container } from "@/components/Container";
import { DetailErrorDisplay } from "@/components/DetailErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ServiceHostnameSection } from "@/components/dns/ServiceHostnameSection";
import { StackErrorsSection } from "@/components/errors/StackErrorsSection";
import { DeployFilterToggle } from "@/components/service/DeployFilterToggle";
import { DeployHistorySection } from "@/components/service/DeployHistorySection";
import { RequestsSection } from "@/components/stack/RequestsSection";
import { ResourcesSection } from "@/components/stack/ResourcesSection";
import { StackAlertsSection } from "@/components/stack/StackAlertsSection";
import { StackBranchDeploySection } from "@/components/stack/StackBranchDeploySection";
import { StackDangerZoneSection } from "@/components/stack/StackDangerZoneSection";
import { ServicesSection } from "@/components/stack/ServicesSection";
import { StackEnvironmentSection } from "@/components/stack/StackEnvironmentSection";
import { StackRunbooksSection } from "@/components/stack/StackRunbooksSection";
import { StackDatabaseSection } from "@/components/stack/StackDatabaseSection";
import { StackJobsSection } from "@/components/stack/StackJobsSection";
import { StackDockerfileNotice } from "@/components/stack/StackDockerfileNotice";
import { StackSecretsChangedNotice } from "@/components/stack/StackSecretsChangedNotice";
import { StackLogsSection } from "@/components/stack/StackLogsSection";
import { StackHeaderSection } from "@/components/stack/StackHeaderSection";
import { StackLiveHero } from "@/components/stack/StackLiveHero";
import { DEFAULT_STACK_SECTION, isStackSection, StackNav, type StackSection } from "@/components/stack/StackNav";
import { StackWaitingPushNotice } from "@/components/stack/StackWaitingPushNotice";
import { StackTabs, type StackTab } from "@/components/stack/StackTabs";
import { StackVulnerabilitiesSection } from "@/components/stack/StackVulnerabilitiesSection";
import { SettingsShell } from "@/components/settings/SettingsShell";
import { useAreaAccess, useHasInstancePermission } from "@/hooks/AccessHooks";
import { useFetchStackDatabase } from "@/hooks/StackDatabaseHooks";
import { useFetchExposures } from "@/hooks/DnsHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchStack, useFetchStackDeploys, useFetchStackServices } from "@/hooks/StackHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { keptRecordsClause } from "@/models/DNS";
import type { Container as StackContainer } from "@/models/Stack";
import { projectSettingsPath, projectTokenById } from "@/models/Project";
import { isMissing } from "@/utils/isMissing";

// A run stack's one container: its observed image, else the declared one. A compose stack has no single image.
const imageOf = (c: StackContainer | undefined): string | undefined => c?.image || c?.declared.image;

interface StackPageProps {
  // Each tab is its own route; Settings carries its section as the next path segment.
  tab?: StackTab;
}

export const StackPage = ({ tab = "overview" }: StackPageProps) => {
  const { stackId = "", section: pathSection, service } = useParams();
  const { data: stack, isPending, error } = useFetchStack(stackId);
  const { data: projects = [] } = useFetchProjects();
  const { data: services } = useFetchStackServices(stackId);
  const { data: deploys } = useFetchStackDeploys(stackId);
  const can = useAreaAccess(stack?.project_id || undefined);
  const showExposures = useHasInstancePermission("dns:read");
  const showLogs = can?.("stackLogs") ?? false;
  const wsPath = useWorkspacePath();
  const { data: database } = useFetchStackDatabase(stack);
  const { data: exposures } = useFetchExposures(showExposures);

  const requested: StackSection = isStackSection(pathSection) ? pathSection : DEFAULT_STACK_SECTION;
  const showBranches = !!stack && !stack.derived_from;
  const hidden = (requested === "branches" && !showBranches) || (requested === "exposures" && !showExposures);
  const section = hidden ? DEFAULT_STACK_SECTION : requested;

  const latest = deploys?.items[0];
  const lastHealthy = deploys?.last_healthy ?? undefined;
  const containerIds = new Set((services ?? []).map((c) => c.id));
  const hostnames = (exposures ?? [])
    .filter((e) => !!e.service_id && containerIds.has(e.service_id))
    .map((e) => e.hostname);
  const keptRecords = keptRecordsClause(exposures, [...hostnames, ...(stack?.branch_deployments ?? []).flatMap((copy) => copy.hostnames ?? [])]);
  // An instance stack (a gateway) has no project; Topology is where it lives.
  const projectPath = wsPath(stack?.project_id ? projectSettingsPath(projectTokenById(projects, stack.project_id)) : "/topology");
  const image = latest?.image || (stack?.strategy === "run" ? imageOf(services?.[0]) : undefined);

  return (
    <Container className="py-8">
      {isPending && <LoadingDisplay />}
      {error && <DetailErrorDisplay error={error} />}
      {stack && !isMissing(error) && (
        <div className="space-y-6">
          <StackHeaderSection stack={stack} rollbackTo={deploys?.rollback_to ?? undefined} rollbackRefused={deploys?.rollback_refused} image={image} />
          <StackSecretsChangedNotice stack={stack} image={image} />
          {deploys?.waiting_push && <StackWaitingPushNotice stack={stack} push={deploys.waiting_push} />}
          <StackDockerfileNotice deploys={deploys?.items ?? []} />
          <StackTabs
            stackId={stack.id}
            active={tab}
            showLogs={showLogs}
            showDatabase={!!database}
            deployCount={deploys?.total}
            trailing={tab === "deploys" && !!deploys?.total && <DeployFilterToggle />}
          />
          {/* Under the tabs, so switching to Settings, which leaves the strip out, never moves the tab row. */}
          {tab !== "settings" && <StackLiveHero stack={stack} latest={latest} lastHealthy={lastHealthy} hostnames={hostnames} />}
          {tab === "overview" && <ServicesSection stackId={stack.id} />}
          {tab === "overview" && <StackRunbooksSection stack={stack} />}
          {tab === "overview" && <RequestsSection stack={stack} />}
          {tab === "overview" && <ResourcesSection stack={stack} />}
          {tab === "deploys" && <DeployHistorySection stackId={stack.id} lastHealthy={lastHealthy} />}
          {tab === "jobs" && services && <StackJobsSection stack={stack} services={services.map((c) => c.name)} />}
          {tab === "database" && database && <StackDatabaseSection stack={stack} database={database} />}
          {tab === "vulnerabilities" && <StackVulnerabilitiesSection stack={stack} />}
          {tab === "logs" && <StackLogsSection stackId={stack.id} service={service} />}
          {tab === "errors" && <StackErrorsSection stack={stack} />}
          {tab === "settings" && (
            <SettingsShell key={stack.id} section={section} nav={<StackNav stackId={stack.id} active={section} showBranches={showBranches} showExposures={showExposures} />}>
              {section === "environment" && <StackEnvironmentSection stack={stack} image={image} />}
              {section === "alerts" && <StackAlertsSection stack={stack} />}
              {section === "exposures" && <ServiceHostnameSection containers={services ?? []} />}
              {section === "branches" && <StackBranchDeploySection stack={stack} />}
              {section === "danger" && <StackDangerZoneSection stack={stack} projectPath={projectPath} hostnames={hostnames} keptRecords={keptRecords} database={database ?? undefined} />}
            </SettingsShell>
          )}
        </div>
      )}
    </Container>
  );
};
