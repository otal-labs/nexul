import { deployOutcome } from "@nexul/client-core/deployOutcome";
import { ContainerStatus } from "@nexul/client-core/deployStates";
import { elapsedShort } from "@nexul/client-core/duration";
import { failingCheckNames } from "@nexul/client-core/stackChecks";
import { shownServices } from "@nexul/client-core/stackServices";

import { Link } from "react-router";

import { HealthDot } from "@/components/service/HealthDot";
import { formatRelativeTime } from "@/components/service/DeployTime";
import { MonoRef } from "@/components/MonoRef";
import { OverflowCount } from "@/components/OverflowCount";
import { HeroCell, HeroDetail, HeroLine, StackHostnamesCell, StackRequestsCell } from "@/components/stack/StackHeroCells";
import { useFetchStackChecks } from "@/hooks/StackCheckHooks";
import { useFetchStackServices } from "@/hooks/StackHooks";
import { useNow } from "@/hooks/useNow";
import { useActorNamer } from "@/hooks/usePersonNamer";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import { isServiceDown, type Container, type Deploy, type StackWithBranches } from "@/models/Stack";
import { errorRateHealth, errorRateOf } from "@/utils/ErrorRateUtility";
import { imageShortName } from "@/utils/ImageRefUtility";
import { formatClockTime } from "@/utils/TimeUtility";

interface StackLiveHeroProps {
  stack: StackWithBranches;
  latest: Deploy | undefined;
  lastHealthy: Deploy | undefined;
  hostnames: string[];
}

// A runner reports what it sees after each deploy and each container event; older than this, Health says how old it is.
const STALE_MS = 60 * 60_000;

const downNames = (services: Container[], stack: StackWithBranches): string[] => [
  ...new Set([...(stack.outages ?? []).map((o) => o.service), ...services.filter((c) => isServiceDown(c, stack.outages)).map((c) => c.name)]),
];

// Somebody stopped every one of them by hand, or a deploy left it out: nothing crashed.
const allStopped = (names: string[], services: Container[], stack: StackWithBranches): boolean =>
  !stack.outages?.length && names.every((name) => services.some((c) => c.name === name && c.status === ContainerStatus.Stopped));

const episodeLink = "hover:underline hover:underline-offset-2";

const newestObservation = (services: Container[]): string => services.map((c) => c.observed_at ?? "").reduce((a, b) => (a > b ? a : b), "");

const Health = ({ services, stack }: { services: Container[] | undefined; stack: StackWithBranches }) => {
  const names = services && !stack.sleep?.asleep ? downNames(services, stack) : [];
  const total = services?.length ?? 0;
  // A pending service was never reported, so nobody can call it up.
  const up = services?.filter((c) => c.status !== ContainerStatus.Pending).length ?? 0;
  const stopped = !!services && allStopped(names, services, stack);
  const state = stopped ? "stopped" : "down";
  // Names once each: a service can run in several containers. One that is down is named above already.
  const unhealthy = stack.sleep?.asleep ? [] : (stack.degraded ?? []).filter((d, i, all) => !names.includes(d.service) && all.findIndex((o) => o.service === d.service) === i);
  const onlyUnhealthy = unhealthy.length === 1 ? unhealthy[0] : undefined;
  const rate = errorRateHealth(stack);
  const { data: checks } = useFetchStackChecks(stack.id);
  const failing = failingCheckNames(checks?.checks);
  const observed = services ? newestObservation(services) : "";
  const now = useNow(false);
  const stale = !stack.reporting && !!observed && now - Date.parse(observed) > STALE_MS;
  const seen = stale ? `observed ${formatRelativeTime(observed)}` : "";
  const asleep = !!stack.sleep?.asleep;
  const clear = !asleep && !!services && names.length === 0 && unhealthy.length === 0 && !rate && failing.length === 0;
  const wsPath = useWorkspacePath();
  const episodePath = (id: string) => wsPath(`/stacks/${stack.id}/episodes/${id}`);
  // One service down opens its outage's page; with several, each service's row below links its own.
  const outage = names.length === 1 ? stack.outages?.find((o) => o.service === names[0]) : undefined;
  const openRate = rate?.tone === "warning" ? stack.error_rate_episode : undefined;
  return (
    <HeroCell label="Health">
      {!services && <HeroDetail>—</HeroDetail>}
      {asleep && <HeroLine dot="bg-muted-foreground">{stack.sleep?.waking ? "Waking up" : "Asleep"}</HeroLine>}
      {asleep && stack.sleep?.since && <HeroDetail indent>{formatRelativeTime(stack.sleep.since)}</HeroDetail>}
      {/* Services are listed at a deploy; after it only a connected runner tells of one that stops, so without one an old list is not today's health. */}
      {clear && up === total && !stale && <HeroLine dot="bg-success">No issues</HeroLine>}
      {clear && up === total && stale && <HeroLine dot="bg-muted-foreground">No recent report</HeroLine>}
      {clear && up < total && <HeroLine dot="bg-muted-foreground">No report yet</HeroLine>}
      {/* One line, so the count and its age read as one sentence. */}
      {clear && <HeroDetail indent>{[`${up} of ${total} up`, seen].filter(Boolean).join(" · ")}</HeroDetail>}
      {names.length > 0 && (
        <HeroLine dot={stopped ? "bg-muted-foreground" : "bg-destructive"}>
          {outage && (
            <Link to={episodePath(outage.id)} className={episodeLink}>
              {`${names[0]} down`}
            </Link>
          )}
          {names.length === 1 && !outage && `${names[0]} ${state}`}
          {names.length > 1 && (
            <OverflowCount label={`${names.length} of ${total} ${state}`} items={names} className="font-sans">
              {`${names.length} of ${total} ${state}`}
            </OverflowCount>
          )}
        </HeroLine>
      )}
      {failing.length > 0 && (
        <HeroLine dot="bg-destructive">
          {failing.length === 1 && `${failing[0]} failing`}
          {failing.length > 1 && (
            <OverflowCount label={`${failing.length} checks failing`} items={failing} className="font-sans">
              {`${failing.length} checks failing`}
            </OverflowCount>
          )}
        </HeroLine>
      )}
      {unhealthy.length > 0 && (
        <HeroLine dot="bg-warning-mark">
          {onlyUnhealthy && (
            <Link to={episodePath(onlyUnhealthy.id)} className={episodeLink}>
              {`${onlyUnhealthy.service} unhealthy`}
            </Link>
          )}
          {unhealthy.length > 1 && (
            <OverflowCount label={`${unhealthy.length} of ${total} unhealthy`} items={unhealthy.map((d) => d.service)} className="font-sans">
              {`${unhealthy.length} of ${total} unhealthy`}
            </OverflowCount>
          )}
        </HeroLine>
      )}
      {onlyUnhealthy && <HeroDetail indent>{`since ${formatClockTime(onlyUnhealthy.started_at)}`}</HeroDetail>}
      {/* The rule's own window, which the Requests cell's hour would otherwise contradict. */}
      {rate && (
        <HeroLine dot={rate.tone === "warning" ? "bg-warning-mark" : "bg-success"}>
          {openRate && (
            <Link to={episodePath(openRate.id)} className={episodeLink}>
              {`${rate.text} · ${errorRateOf(stack).minutes} min`}
            </Link>
          )}
          {!openRate && rate.text}
        </HeroLine>
      )}
      {rate && <HeroDetail indent>{`${rate.tone === "warning" ? "since" : "at"} ${formatClockTime(rate.at)}`}</HeroDetail>}
      {!clear && !asleep && seen && <HeroDetail indent>{`last ${seen}`}</HeroDetail>}
    </HeroCell>
  );
};

// The newest attempt and its own facts, then the image that is live now, always marked "live" so it never reads as the attempt's.
const LastDeploy = ({ latest, lastHealthy }: { latest: Deploy | undefined; lastHealthy: Deploy | undefined }) => {
  const inFlight = latest?.status === "running" || latest?.status === "pending";
  const now = useNow(inFlight);
  const actorName = useActorNamer();
  const live = latest?.status === "healthy" ? latest : lastHealthy;
  const facts = [!inFlight && latest && formatRelativeTime(latest.created_at), actorName(latest?.triggered_by)].filter(Boolean).join(" · ");
  return (
    <HeroCell label="Last deploy">
      {!latest && <p className="text-sm text-muted-foreground">No deploys yet</p>}
      {latest && (
        <p className="flex min-w-0 items-center gap-2 text-sm font-medium">
          <HealthDot status={latest.status} className="shrink-0 animate-none" />
          {inFlight ? `${deployOutcome(latest.status)} · ${elapsedShort(latest.created_at, now)}` : deployOutcome(latest.status)}
        </p>
      )}
      {facts && <HeroDetail indent><span className="truncate">{facts}</span></HeroDetail>}
      {live?.image && (
        <HeroDetail indent>
          <span className="mr-1.5 shrink-0">live</span>
          <MonoRef value={imageShortName(live.image)} kind="image" title={live.image} className="text-foreground" />
        </HeroDetail>
      )}
    </HeroCell>
  );
};

// What a stack is doing right now, read before anything else on its page: one strip, health first.
export const StackLiveHero = ({ stack, latest, lastHealthy, hostnames }: StackLiveHeroProps) => {
  const { data: listed } = useFetchStackServices(stack.id);
  return (
    <div className="@container">
      <section
        aria-label="Live status"
        className={cn(
          "grid grid-cols-2 gap-x-6 gap-y-5 rounded-lg bg-surface-2 px-5 py-4 ring-1 ring-border",
          "@3xl:grid-cols-4",
        )}
      >
        <Health services={listed && shownServices(listed, stack)} stack={stack} />
        <LastDeploy latest={latest} lastHealthy={lastHealthy} />
        <StackRequestsCell stack={stack} />
        <StackHostnamesCell hostnames={hostnames} />
      </section>
    </div>
  );
};
