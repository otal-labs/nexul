import { MoonIcon, ScrollTextIcon, TriangleAlert, XCircle } from "lucide-react";
import { Link } from "react-router";

import { machineAnswer } from "@nexul/client-core/actionState";
import { ContainerStatus } from "@nexul/client-core/deployStates";
import type { DegradedEpisode, ServiceOutage } from "@nexul/client-core/episode";

import { NoFillBadge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { MonoRef } from "@/components/MonoRef";
import { OverflowCount } from "@/components/OverflowCount";
import { ContainerStatusBadge } from "@/components/stack/ContainerStatusBadge";
import { ContainerTerminalButton } from "@/components/stack/ContainerTerminalButton";
import { ServiceDegradedLine, ServiceOutageLine } from "@/components/stack/ServiceOutageLine";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import type { Machine } from "@/models/Runner";
import { parseContainerPort, type Container, type ContainerPort } from "@/models/Stack";
import { imageShortName } from "@/utils/ImageRefUtility";

interface ServiceRowProps {
  container: Container;
  // False for one known only from its open episode, whose logs and terminal the server can't open.
  listed: boolean;
  // The machine it runs on, for a viewer who can see it.
  machine: Machine | undefined;
  hostnames: string[];
  outage?: ServiceOutage | undefined;
  degraded?: DegradedEpisode | undefined;
  // Its stack is a sleeping branch copy, so the runner's last word on it is out of date.
  asleep: boolean;
  deployNote: string;
}

const imageOf = (c: Container): string => c.image || c.declared.image || c.declared.build || "";

const hostLabel = (host: string): string => (host.includes(":") ? host : `:${host}`);

const portText = (name: string, port: ContainerPort): string =>
  `${name}:${port.container}${port.proto !== "tcp" ? `/${port.proto}` : ""}${port.host ? ` → host ${hostLabel(port.host)}` : ""}`;

// How the service is reached: its first public hostname, else its first address on the stack's network; the rest behind a count.
const Reach = ({ name, hostnames, ports }: { name: string; hostnames: string[]; ports: ContainerPort[] }) => {
  const all = [...hostnames, ...ports.map((port) => portText(name, port))];
  const [host] = hostnames;
  const [port] = ports;
  return (
    <span className="flex min-w-0 items-center gap-1.5 font-mono text-xs">
      {host && (
        <a
          href={`https://${host}`}
          target="_blank"
          rel="noreferrer"
          // As wide as the hostname, so "+N" follows it; narrower only when the column is.
          style={{ width: `${host.length}ch` }}
          className="min-w-0 shrink text-foreground underline-offset-2 hover:underline"
        >
          <MonoRef value={host} kind="hostname" />
        </a>
      )}
      {!host && port && <span className="truncate text-muted-foreground">{`${name}:${port.container}`}</span>}
      {all.length > 1 && (
        <OverflowCount label={`${all.length - 1} more ${all.length === 2 ? "address" : "addresses"}`} items={all.slice(1)} className="text-muted-foreground" />
      )}
      {all.length === 0 && <span className="text-muted-foreground">no ports</span>}
    </span>
  );
};

const LogsButton = ({ container }: { container: Container }) => {
  const wsPath = useWorkspacePath();
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button asChild variant="ghost" size="icon" className="size-7 text-muted-foreground">
          <Link to={wsPath(`/stacks/${container.stack_id}/logs/${container.name}`)} aria-label={`Logs of ${container.name}`}>
            <ScrollTextIcon aria-hidden />
          </Link>
        </Button>
      </TooltipTrigger>
      <TooltipContent>Logs</TooltipContent>
    </Tooltip>
  );
};

// One line per service: name and status, the image, how it is reached, and its terminal and logs; an open outage or a failing healthcheck adds why under it.
export const ServiceRow = ({ container, listed, machine, hostnames, outage, degraded, asleep, deployNote }: ServiceRowProps) => {
  // Its last deploy may have left it "healthy"; asleep and down both outrank a health nobody checks then.
  const unhealthy = !outage && !asleep ? degraded : undefined;
  const canReadLogs = (useAreaAccess()?.("stackLogs") ?? false) && listed;
  const opensShells = listed && !!machine && machineAnswer(machine, "machines:shell").allowed;
  const up = !asleep && !!container.container_name && (container.status === ContainerStatus.Running || container.status === ContainerStatus.Healthy);
  const image = imageOf(container);
  const ports = (container.ports ?? []).map(parseContainerPort).filter((p): p is ContainerPort => p != null);
  const addresses = [...hostnames, ...ports.map((port) => portText(container.name, port))];
  // Narrow, the reach column drops; the name's tooltip keeps the container, every address and what the next deploy does.
  const nameTitle = [container.container_name ? `container ${container.container_name}` : container.name, ...addresses, deployNote]
    .filter(Boolean)
    .join("\n");
  // The 14px name centres 1px lower than the 12px mono beside it; lifted so the row shares one baseline.
  const name = (
    <span className="min-w-0 -translate-y-px truncate text-sm leading-4 font-medium text-foreground" title={nameTitle}>
      {container.name}
    </span>
  );
  const imageText = image && (
    <MonoRef value={imageShortName(image)} kind="image" title={image} className="text-xs text-muted-foreground" />
  );
  return (
    <li className="py-2.5">
      <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)_6rem_auto] items-center gap-x-6 @3xl:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)_minmax(0,1fr)_6rem_auto]">
        {name}
        <span className="min-w-0">{imageText}</span>
        <span className="hidden min-w-0 @3xl:block">
          <Reach name={container.name} hostnames={hostnames} ports={ports} />
        </span>
        {/* An open outage outranks the runner's last word: the row reads down, and the line under it says why. */}
        <span className="justify-self-end">
          {outage && (
            <NoFillBadge icon={XCircle} color="text-destructive" className="text-foreground">
              down
            </NoFillBadge>
          )}
          {!outage && asleep && (
            <NoFillBadge icon={MoonIcon} color="text-muted-foreground">
              asleep
            </NoFillBadge>
          )}
          {unhealthy && (
            <NoFillBadge icon={TriangleAlert} color="text-warning-mark" className="text-foreground">
              unhealthy
            </NoFillBadge>
          )}
          {!outage && !asleep && !unhealthy && <ContainerStatusBadge status={container.status} />}
        </span>
        {/* As wide on every row, so a stopped service keeps the columns in line. */}
        <span className={cn("flex min-w-7 justify-end gap-1", opensShells && canReadLogs && "min-w-15")}>
          {machine && opensShells && <ContainerTerminalButton container={container} machine={machine} up={up} />}
          {canReadLogs && <LogsButton container={container} />}
        </span>
      </div>
      {outage && (
        <div className="mt-1">
          <ServiceOutageLine stackId={container.stack_id} outage={outage} />
        </div>
      )}
      {unhealthy && (
        <div className="mt-1">
          <ServiceDegradedLine stackId={container.stack_id} episode={unhealthy} />
        </div>
      )}
    </li>
  );
};
