# Outbox

TLC reached more states than the chart budget of 500, so the chart draws only the bug paths: 8 states and 5 arrows.
The chart does not draw 4 steps that stay in one chart state.
The step the relay hands the event to the subscribers changes Deduped subscriber and Subscriber without dedupe at the same time.

## NoLostEvent breaks
The shortest path has 8 steps:
0. Outbox row Not written, Dead letter None, Deduped subscriber Does not have it, Subscriber without dedupe Does not have it
1. a write commits with its row: Outbox row Waiting for the relay, Dead letter None, Deduped subscriber Does not have it, Subscriber without dedupe Does not have it
2. the relay wakes: Outbox row Waiting for the relay, Dead letter None, Deduped subscriber Does not have it, Subscriber without dedupe Does not have it
3. the relay reads the unpublished rows: Outbox row Waiting for the relay, Dead letter None, Deduped subscriber Does not have it, Subscriber without dedupe Does not have it
4. the relay hands the event to the subscribers: Outbox row Waiting for the relay, Dead letter None, Deduped subscriber Has the event, Subscriber without dedupe Has the event
5. the relay marks the row published: Outbox row Marked published, Dead letter None, Deduped subscriber Has the event, Subscriber without dedupe Has the event
6. a subscriber takes the event: Outbox row Marked published, Dead letter None, Deduped subscriber Has the event, Subscriber without dedupe Has the event
7. a handler fails: Outbox row Marked published, Dead letter None, Deduped subscriber Has the event, Subscriber without dedupe Has the event
8. the dead-letter write fails: Outbox row Marked published, Dead letter None, Deduped subscriber Has the event, Subscriber without dedupe Does not have it

## Rules not checked
RolledBackPublishesNothing, DedupedRunsOnce, RedeliveredOnlyWithCause, NoLostWakeup, NoDeadlock
After the first break, each TLC run stops at 100,000 distinct states. A run reached that bound before it checked these rules in every state.
