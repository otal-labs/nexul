# Deploy

TLC reached 1,848 states, more than the chart budget of 500, so the chart draws only the bug paths: 10 states and 10 arrows.
The chart does not draw 10 steps that stay in one chart state.

## NoStuckPending breaks
The shortest path has 3 steps:
0. Deploy Pending, Server side Request waiting in the outbox, Runner Not started
1. the server takes the request: Deploy Pending, Server side Being handed to the runner, Runner Not started
2. the server finds the runner idle: Deploy Pending, Server side Being handed to the runner, Runner Not started
3. the build's clone credential is refused: Deploy Pending, Server side Nowhere, Runner Not started

## NoDeadlock breaks
The shortest path has 7 steps:
0. Deploy Pending, Server side Request waiting in the outbox, Runner Not started
1. someone presses Cancel: Deploy Pending, Server side Request waiting in the outbox, Runner Not started
2. the server takes the request: Deploy Pending, Server side Being handed to the runner, Runner Not started
3. the runner disconnects: Deploy Pending, Server side Being handed to the runner, Runner Not started
4. the server queues it: Deploy Pending, Server side In the server's queue, Runner Not started
5. the server crashes: Deploy Pending, Server side Server down, Runner Not started
6. the server boots: Deploy Pending, Server side Nowhere, Runner Not started
7. the runner reconnects: Deploy Pending, Server side Nowhere, Runner Not started

## CancelledBeforeStartNeverRuns breaks
The shortest path has 8 steps:
0. Deploy Pending, Server side Request waiting in the outbox, Runner Not started
1. someone presses Cancel: Deploy Pending, Server side Request waiting in the outbox, Runner Not started
2. the cancel is written: Deploy Pending, Server side Request waiting in the outbox, Runner Not started
3. the server takes the request: Deploy Pending, Server side Being handed to the runner, Runner Not started
4. the server finds the runner idle: Deploy Pending, Server side Being handed to the runner, Runner Not started
5. the cancel reaches the server's runner handler: Deploy Pending, Server side Being handed to the runner, Runner Not started
6. the server gives the runner the job: Deploy Pending, Server side On the runner's connection, Runner Not started
7. the job goes to the runner: Deploy Pending, Server side On the runner's connection, Runner Not started
8. the runner reads a frame: Deploy Pending, Server side On the runner's connection, Runner Running

## FailedNeverLeftRunning breaks
The shortest path has 11 steps:
0. Deploy Pending, Server side Request waiting in the outbox, Runner Not started
1. the server takes the request: Deploy Pending, Server side Being handed to the runner, Runner Not started
2. the server finds the runner idle: Deploy Pending, Server side Being handed to the runner, Runner Not started
3. the server gives the runner the job: Deploy Pending, Server side On the runner's connection, Runner Not started
4. the runner disconnects: Deploy Pending, Server side Being handed to the runner, Runner Not started
5. the job goes to the runner: Deploy Pending, Server side In the server's queue, Runner Not started
6. the runner reconnects: Deploy Pending, Server side In the server's queue, Runner Not started
7. the queue hands it to the runner: Deploy Pending, Server side Being handed to the runner, Runner Not started
8. the server gives the runner the job: Deploy Pending, Server side On the runner's connection, Runner Not started
9. the job goes to the runner: Deploy Pending, Server side On the runner's connection, Runner Not started
10. the runner reads a frame: Deploy Pending, Server side On the runner's connection, Runner Running
11. the status is saved: Deploy Failed, Server side On the runner's connection, Runner Running

## Rules that hold
StoppedNeverHealthy, TerminalStays
