# A test result names the deploy it was made against

Builds on ADR 0225.

A tester presses Pass, another push lands, and the result no longer says what it was about. A ticket's test target
pointed at its branch's preview by URL only, and the evidence block tied a result to the pull request's heads, not to the
build the tester looked at.

Decision: a ticket's test target names the deploy its environment runs now, the newest healthy deploy of the branch
deployment (the copy a branch deploy rule made for that branch) behind the target, as `deploy_id` and `commit`. When a
person or an agent records Pass or Fail, the tickets use-case reads the target at that moment and puts its deploy and
commit on `ticket.test_passed` and `ticket.test_failed`, on the thread message ("Tested on deploy … at commit …"), and on
the evidence row (`ticket_evidence.deploy_id` and `deploy_commit`, migration 0207). `ticket_get` returns both on
`test_target` and on `evidence.test`, and the ticket page shows them under where to test and on the evidence block's
test row.

- **The server's word, never the caller's.** Neither `ticket_test_report` nor the HTTP route takes a deploy or a commit,
  so a result cannot claim a build it was not made against. The target is the one the caller is shown, so what the
  tester opened and what is recorded agree unless a deploy lands in between.
- **A branch is tied to a ticket by its branch link, and a pull request brings its branch.** The preview is found from
  the ticket's linked branches, as the test target already was. A pull request that links itself to a ticket now links
  the branch it merges from too (`head_branch` on `git.pr_opened`), so a ticket linked only by its pull request finds
  its preview. A fork's branch lives in another repository, which no rule of this one deploys, so it links none.
- **No preview, no deploy.** A branch no rule copies falls back to the shared test environment, with its deploy named
  the same way; with neither, the target stays empty, the result records no deploy, and production is still never
  offered. A preview whose deploys all failed or still run names none, and the panel says **not deployed yet**.
- **Stale is still by head; proven also needs the tested commit on the head.** A result is greyed out when the pull
  request's head moves (ADR 0225). CI moves the head the moment its check run starts, while the preview of that commit
  still builds, so a pass made then sits on the new head but tested the previous deploy: the block is proven only when
  the tested deploy's commit is one of the current heads (or no deploy was recorded). The mismatch is not made a
  second stale rule, because Nexul's head lags on a repository without checks and would grey out every fresh result
  there; the tested commit is shown beside the head instead.
- **Warn, never block.** A stale result never blocks a merge; it greys out and the proven marker drops, as before.

Known limits: a deploy that lands between opening the target and pressing Pass is the one recorded. In a repository
without checks the head never moves, so a pass there never greys out after newer deploys land (nor does it reach
proven); marking a pass stale when a newer deploy of its branch lands is later work. The phone app shows neither the
tested commit nor the stale marker yet. A re-run of Verify
on a new deploy, a history of results per deploy, and creating a preview on demand are later work.

The cost: one read of the copy's newest healthy deploy per test target read, which every `ticket_get` and every result
makes. It seeks `idx_deploys_stack_created` (the status column is kept out of index choice, since without statistics
SQLite otherwise walks every healthy deploy on the instance), so it stays one stack's rows however many deploys the
instance has. And two text columns per evidence row. `ticket_get`'s description is unchanged, so the MCP budget is untouched.

Rejected: taking the deploy from the caller, which an agent could get wrong or make up; marking a result stale when the
tested commit is not a current head, for the lag above; and finding the preview by a deploy whose commit equals the pull
request's head, which finds nothing while a new commit builds.

Decided 2026-12-10.
