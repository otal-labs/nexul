# RunQueue

TLC reached more states than the chart budget of 500, so the chart draws only the bug paths: 10 states and 11 arrows.
The chart does not draw 21 steps that stay in one chart state.
The step a pressed run starts working changes Ticket and Computer at the same time.
The step the earlier run works again changes Ticket and Computer at the same time.
The step the queued run starts working changes Ticket and Computer at the same time.

## PersonChangeDropsNoRun breaks
The shortest path has 5 steps:
0. Queued run on the ticket Waiting, Ticket No run going, Computer Idle
1. the queue picks the run: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
2. the queue sees the ticket free: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
3. the queue checks one at a time: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
4. the auto play's person changes from A to B: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
5. the queue finds the auto play runs as someone else: Queued run on the ticket Skipped, Ticket No run going, Computer Idle

## OneRunPerTicket breaks
The shortest path has 7 steps:
0. Queued run on the ticket Waiting, Ticket No run going, Computer Idle
1. A presses Run: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
2. A's press takes their turn: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
3. A's press finds the ticket free: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
4. someone continues the earlier run: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
5. the continue finds the ticket free: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
6. a pressed run starts working: Queued run on the ticket Waiting, Ticket One run going, Computer Full
7. the earlier run works again: Queued run on the ticket Waiting, Ticket Two runs going, Computer Over its runs at once

## QueuedRunWaitsForRoom breaks
The shortest path has 12 steps:
0. Queued run on the ticket Waiting, Ticket No run going, Computer Idle
1. the queue picks the run: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
2. the queue sees the ticket free: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
3. the queue checks one at a time: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
4. the queue checks the run again: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
5. the queue starts the run: Queued run on the ticket Starting, Ticket No run going, Computer Idle
6. the queue waits its person's turn: Queued run on the ticket Starting, Ticket No run going, Computer Idle
7. the computer has room: Queued run on the ticket Starting, Ticket No run going, Computer Idle
8. the start finds the ticket free: Queued run on the ticket Starting, Ticket No run going, Computer Idle
9. someone continues the earlier run: Queued run on the ticket Starting, Ticket No run going, Computer Idle
10. the continue finds the ticket free: Queued run on the ticket Starting, Ticket No run going, Computer Idle
11. the earlier run works again: Queued run on the ticket Starting, Ticket One run going, Computer Full
12. the queued run starts working: Queued run on the ticket Starting, Ticket Two runs going, Computer Over its runs at once

## RunsAsItsPerson breaks
The shortest path has 13 steps:
0. Queued run on the ticket Waiting, Ticket No run going, Computer Idle
1. the queue picks the run: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
2. the queue sees the ticket free: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
3. the queue checks one at a time: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
4. the queue checks the run again: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
5. the auto play's person changes from A to B: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
6. waiting runs move to the new person: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
7. waiting runs move to the new person: Queued run on the ticket Waiting, Ticket No run going, Computer Idle
8. the queue starts the run: Queued run on the ticket Starting, Ticket No run going, Computer Idle
9. the queue waits its person's turn: Queued run on the ticket Starting, Ticket No run going, Computer Idle
10. the computer has room: Queued run on the ticket Starting, Ticket No run going, Computer Idle
11. the start finds the ticket free: Queued run on the ticket Starting, Ticket No run going, Computer Idle
12. the queued run starts working: Queued run on the ticket Starting, Ticket One run going, Computer Full
13. the run is marked started: Queued run on the ticket Started, Ticket One run going, Computer Full

## Rules not checked
OneRunPerItem, DecidedNeverRuns, StartedHasItsTrail, NoOrphanRun, OneAtATime, NoStuckDispatching, NoDeadlock
After the first break, each TLC run stops at 100,000 distinct states. A run reached that bound before it checked these rules in every state.
