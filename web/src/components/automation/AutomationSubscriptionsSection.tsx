import { Badge } from "@/components/ui/badge";
import { EmptyRow } from "@/components/EmptyRow";
import { InlineNotice } from "@/components/InlineNotice";
import { Microheader } from "@/components/Microheader";
import type { Automation } from "@/models/Automation";

interface AutomationSubscriptionsSectionProps {
  subscriptions: string[];
  unheard?: Automation["unheard"];
}

// Subscriptions are declared in code and announced at dial-in — the UI displays them, never edits them.
export const AutomationSubscriptionsSection = ({ subscriptions, unheard = [] }: AutomationSubscriptionsSectionProps) => (
  <section aria-labelledby="reacts-to" className="space-y-2">
    <Microheader id="reacts-to">Reacts to</Microheader>
    {unheard.length > 0 && (
      <InlineNotice tone="warning" title={`${unheard.length} of these ${unheard.length === 1 ? "isn't" : "aren't"} sent`}>
        Its scopes don&apos;t cover {unheard.map(({ topic, needs }) => `${topic} (${needs})`).join(", ")}. Make a new automation with what is missing.
      </InlineNotice>
    )}
    {subscriptions.length === 0 && <EmptyRow flush>Announced when its code first connects.</EmptyRow>}
    {subscriptions.length > 0 && (
      <div className="flex flex-wrap gap-1.5">
        {subscriptions.map((topic) => (
          <Badge key={topic} variant="outline" className="font-mono">
            {topic}
          </Badge>
        ))}
      </div>
    )}
  </section>
);
