import { useState } from "react";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useFetchEventTopics, useSetIntegrationTopics } from "@/hooks/IntegrationHooks";
import type { Integration } from "@/models/Integration";

interface IntegrationEventsDialogProps {
  integration: Integration;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

const EventsForm = ({ integration, onClose }: { integration: Integration; onClose: () => void }) => {
  const { data: topics, isPending, error } = useFetchEventTopics();
  const { topics: saved = [], unheard = [], scopes } = integration;
  const [picked, setPicked] = useState(saved);
  const [query, setQuery] = useState("");
  const last = integration.last_delivery;
  const save = useSetIntegrationTopics(integration);
  // What it is subscribed to comes first, so the dialog opens on what it hears.
  const shown = topics?.filter(({ topic }) => topic.includes(query.trim().toLowerCase())).sort((a, b) => Number(saved.includes(b.topic)) - Number(saved.includes(a.topic)));

  const toggle = (topic: string, on: boolean) => setPicked((now) => (on ? [...now, topic] : now.filter((t) => t !== topic)));

  return (
    <>
      <DialogBody className="space-y-3">
        {last?.last_error && last.status !== "delivered" && <InlineNotice title={`${last.topic} wasn't delivered`}>{last.last_error}</InlineNotice>}
        {unheard.length > 0 && (
          <InlineNotice tone="warning" title={`${unheard.length} of its events ${unheard.length === 1 ? "isn't" : "aren't"} sent`}>
            Its permissions don't cover {unheard.map(({ topic, needs }) => `${topic} (${needs})`).join(", ")}. Give it what is missing under Permissions, or untick what it needn't hear.
          </InlineNotice>
        )}
        <Input type="search" aria-label="Filter events" placeholder="Filter events, such as ticket" value={query} onChange={(e) => setQuery(e.target.value)} />
        {isPending && <LoadingDisplay />}
        {error && <ErrorDisplay error={error} />}
        {shown && shown.length === 0 && <EmptyRow flush>No event has that in its name.</EmptyRow>}
        {shown && shown.length > 0 && (
          <ul aria-label="Events" className="max-h-[45vh] overflow-y-auto rounded-md border border-border px-3 py-1">
            {shown.map(({ topic, needs }) => (
              <li key={topic}>
                <label className="flex min-h-9 items-center gap-2 font-mono text-xs pointer-coarse:min-h-11">
                  {/* One it may not hear can only be taken off. */}
                  <Checkbox checked={picked.includes(topic)} disabled={!scopes.includes(needs) && !picked.includes(topic)} onCheckedChange={(on) => toggle(topic, on === true)} />
                  <span className="min-w-0 truncate">{topic}</span>
                  {!scopes.includes(needs) && <span className="ml-auto shrink-0 text-muted-foreground">needs {needs}</span>}
                </label>
              </li>
            ))}
          </ul>
        )}
      </DialogBody>
      <DialogFooter>
        <span className="mr-auto self-center text-xs text-muted-foreground tabular-nums">{picked.length} picked</span>
        <Button type="button" variant="outline" onClick={onClose}>
          Cancel
        </Button>
        <Button type="button" loading={save.isPending} onClick={() => save.mutate(picked, { onSuccess: onClose })}>
          Save
        </Button>
      </DialogFooter>
    </>
  );
};

export const IntegrationEventsDialog = ({ integration, open, onOpenChange }: IntegrationEventsDialogProps) => (
  <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>Events for {integration.name}</DialogTitle>
        <DialogDescription>Each goes to its webhook URL, when its permissions cover it and whoever added the integration may open what it is about.</DialogDescription>
      </DialogHeader>
      {open && <EventsForm integration={integration} onClose={() => onOpenChange(false)} />}
    </DialogContent>
  </Dialog>
);
