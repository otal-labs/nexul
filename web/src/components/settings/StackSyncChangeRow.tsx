import type { StackSyncChange } from "@nexul/client-core/stackSync";

const titles: Record<StackSyncChange["kind"], (c: StackSyncChange) => string> = {
  create_stack: (c) => `Create ${c.stack}`,
  change_stack: (c) => `Change ${c.stack}`,
  add_hostname: (c) => `Route ${c.hostname} to ${c.stack}`,
};

interface StackSyncChangeRowProps {
  change: StackSyncChange;
}

export const StackSyncChangeRow = ({ change }: StackSyncChangeRowProps) => (
  <li className="space-y-2 py-3">
    <p className="flex flex-wrap items-baseline justify-between gap-x-4 text-sm font-medium break-words text-foreground">
      {titles[change.kind](change)}
      <span className="text-xs font-normal text-muted-foreground">{change.machine}</span>
    </p>
    <dl className="space-y-1 text-xs">
      {change.fields.map((f) => (
        <div key={f.name} className="flex flex-wrap gap-x-3">
          <dt className="w-28 shrink-0 text-muted-foreground">{f.name.replace("_", " ")}</dt>
          <dd className="min-w-0 font-mono break-all text-foreground">
            {f.now && <del className="text-muted-foreground"><span className="sr-only">now </span>{f.now}</del>}
            {f.now && <span aria-hidden> → </span>}
            <ins className="no-underline"><span className="sr-only">in the file </span>{f.file || "none"}</ins>
          </dd>
        </div>
      ))}
    </dl>
    {change.starts && <p className="text-xs text-pretty text-foreground">{change.starts}.</p>}
    {change.blocked && <p className="text-xs text-pretty text-destructive">Can't be applied: {change.blocked}</p>}
  </li>
);
