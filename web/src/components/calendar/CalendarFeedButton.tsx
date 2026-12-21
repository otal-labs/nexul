import { RssIcon } from "lucide-react";

import { CALENDAR_FEED_LEAD, CALENDAR_FEED_OFF, CALENDAR_FEED_RESET, madeFeedURL } from "@nexul/client-core/calendar";

import { CopyButton } from "@/components/settings/CopyButton";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useDeleteCalendarFeed, useFetchCalendarFeed, useMakeCalendarFeed } from "@/hooks/CalendarHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { formatShortDate } from "@/utils/TimeUtility";

// A server without an instance address answers a path; the browser's own origin is where it is served.
const absolute = (url: string) => new URL(url, window.location.origin).toString();

// The person's own subscription link for a phone or computer calendar; its address is shown only when made or reset.
export const CalendarFeedButton = () => {
  const { data: feed } = useFetchCalendarFeed();
  const make = useMakeCalendarFeed();
  const remove = useDeleteCalendarFeed();
  const { open: confirm } = useConfirmationDialog();
  const url = madeFeedURL(make.data, feed);

  const reset = async () => {
    const ok = await confirm(CALENDAR_FEED_RESET);
    if (ok) make.mutate();
  };

  const turnOff = async () => {
    const ok = await confirm({ ...CALENDAR_FEED_OFF, destructive: true });
    if (!ok) return;
    make.reset();
    remove.mutate();
  };

  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm">
          <RssIcon aria-hidden />
          Subscribe
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80 space-y-3 p-4">
        <div className="space-y-1">
          <p className="text-sm font-medium">Subscribe in your calendar</p>
          <p className="text-xs text-muted-foreground">{CALENDAR_FEED_LEAD}</p>
        </div>
        {url && (
          <div className="space-y-2">
            <p className="text-xs font-medium">Copy the link now. It won't be shown again.</p>
            <div className="flex items-center gap-2 rounded-md bg-surface-2 px-2 py-1.5 ring-1 ring-border">
              <code className="min-w-0 flex-1 font-mono text-xs break-all">{absolute(url)}</code>
              <CopyButton value={absolute(url)} label="Copy calendar link" iconOnly variant="ghost" />
            </div>
          </div>
        )}
        {!feed?.on && (
          <Button size="sm" className="w-full" loading={make.isPending} onClick={() => make.mutate()}>
            Make a link
          </Button>
        )}
        {feed?.on && (
          <div className="flex items-center justify-between gap-2">
            {feed.created_at && <p className="text-xs text-muted-foreground">On since {formatShortDate(feed.created_at)}</p>}
            <div className="ml-auto flex gap-2">
              <Button size="sm" variant="outline" loading={make.isPending} onClick={() => void reset()}>
                Reset link
              </Button>
              <Button size="sm" variant="ghost" loading={remove.isPending} onClick={() => void turnOff()}>
                Turn off
              </Button>
            </div>
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
};
