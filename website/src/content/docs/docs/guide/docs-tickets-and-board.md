---
title: Docs, tickets, and the board
description: Write the plan as a doc, break it into tickets, and move them across the project's board to done.
sidebar:
  order: 10
---

Work in Nexul usually starts with a doc: what you want and why. Tickets are the pieces of work cut from it, and the board shows where each one is. All three belong to a project, under its name in the sidebar: **Board**, **Releases**, **Interview**, **Docs**, **Memories**, and **Settings**. [Releases](/docs/guide/releases/) group tickets that ship together.

## Docs

Open **Docs** under the project. The list groups docs by folder, newest first, one line each with the time it was made; the **Created** menu in its header sorts by last edited or by name instead, or by **Custom**: drag a doc up or down its folder to put it where you want. Every sort but Created shows each row's last edit. **Pin** a doc from its row menu to keep it at the top. Pins, the custom order and collapsed folders are kept in your browser, so they're yours alone.

Before you open a doc, the space beside the list shows what is moving: **Needs attention** lists the docs a play is writing or waiting on an answer for, and the newest edits follow under **Today**, **Last 7 days** and **Earlier**, each with its folder, who started it and its first line. **New doc** sits at its top. The list's search narrows it to one **Matching** list. On a narrow window the list fills the page, and the docs that need attention lead it.

Write in the editor with formatting, tables, task lists, and code blocks; type `/` for the block menu. A task list is `- [ ]` lines or **Task list** in that menu; click a box to tick it. A body you can't edit shows its boxes ticked or empty but won't toggle them. To size a table like a spreadsheet, drag a column's right edge or a row's bottom edge. On a tablet, tap a cell and drag the small bars on its right and bottom edges. From the keyboard, put the cursor in a cell and press Alt+Shift+Right or Left to widen or narrow its column, or Alt+Shift+Down or Up to make its row taller or shorter. A row still grows to fit taller text, and the sizes stay when an agent edits the doc. Several people can edit at once: you see who's there and where their cursors are, and edits merge as you type. Until the page has joined the live session, the body shows its saved text and can't be edited yet, so nothing you type lands over it. If an edit can't merge, a banner offers **Keep my version** or **Use server version**.

- **Mention** with `@`: a person, a ticket, or another doc becomes a live chip. Pasting a link to a ticket or doc in the workspace does the same. Mentioning someone tells them in their inbox. A chip you can't open still shows what it points at, with a lock; it doesn't open, and pointing at it says **You don't have access**.
- **Times** pasted as Discord codes, such as `<t:1792867165:F>`, show in each reader's own zone, as they do in [chat](/docs/guide/chat-and-voice/#times-in-everyones-zone). The body keeps the code: put the caret inside one to edit it.
- **Attach** files by pasting, dropping, or `/` then **Image**. The doc's files are listed under the body.
- **Preview** a file by clicking its name in the list, on a doc, a ticket or a memory. Images and SVGs show in place, PDFs open in the browser's viewer, audio plays, and a CSV or TSV shows its header and first 100 rows. A SQLite database or any other type shows **Download** instead; so does a file over 10 MiB. **Download** is always in the preview's header.
- **Diagrams**: a code block in **Mermaid** (a ```` ```mermaid ```` fence in markdown) draws its diagram under the code, in docs, tickets, memories and ticket notes alike. It redraws when you stop typing, and a diagram that doesn't parse says why instead. Labels show as text only, so nothing written in a diagram can run in the page.
- **HTML pages**: `/` then **HTML page** starts a code block whose HTML runs as a page in the body (a ```` ```html-page ```` fence in markdown), for a chart, a mockup or a styled summary. While you edit, the page shows under its code and redraws when you stop typing; readers see only the page. It takes the app's colours and fonts through CSS variables such as `var(--foreground)`, `var(--card)`, `var(--border)` and `var(--brand)`, follows light and dark, and grows to fit what it shows. It runs sandboxed, so it can't see your session or the rest of the doc, and its links open in a new tab. The phone app shows the page too, in the phone's own fonts.
- **Watch** with the eye button in the doc's header; it shows the watcher count and is dimmed while you aren't watching. Watchers hear about edits. You start watching a doc when you create it or save an edit, and **Stop watching** sticks until you choose to watch again.
- **On this page** lists a doc's headings once it has two. On a wide window it sits to the right of the body and marks the section you're reading; on a narrower one, the list icon in the header opens it.

### A doc's tickets

Once tickets name a doc as their source, the switch beside the doc's breadcrumb reads **Doc | Tickets** with their count (and **Questions** when the doc has a clarification). **Tickets** shows how many there are and how many are done, with **Open board** beside them, then one row per ticket in the order they were written: its column's mark, its key and its title. Click a row to open the ticket. The view you pick stays in the page's address, so a link you share opens on it too.

### Report a problem

When a doc is wrong, **Report a problem** in the **⋯** menu at the top of the doc says so in one step. Select the words you mean in the doc first, and the dialog fills in **Passage** with them; edit or clear it as you like. Then say what's wrong and send.

The report goes on the board of the doc's project. The first one opens a ticket labelled `doc-feedback`, with the doc as its source, the passage quoted above your words, and your first line as its title. The doc's own title never goes on the ticket, but the passage does: everyone who can see the project's board sees it, even if a doc rule hides the doc from them, so trim it to what the report needs. While that ticket is open, later reports on the doc go on its thread instead of opening another. Move it to a done column once the doc is fixed, and the next report opens a new one. A report needs read access to the doc and the right to create tickets in its project. Agents file the same report with `ticket_create`, `feedback: true`, the doc's `doc_id`, a `body` and an optional `quote`; the answer's `joined` says whether it went on an open ticket.

### Folders

Every doc lives in one folder of its project, and a folder can sit inside another, up to ten folders deep. New docs land in **Main** unless you start them from another folder's **+**. **New folder** in the list header adds one at the top. A right-click on a folder (on a touch screen, a press held still) starts a doc in it, adds a **New folder** inside it, moves it with **Move to folder** (into another folder, or to **Top level**), renames it, deletes it, or opens its **Permissions…**, whose rules reach every doc and folder inside it (see [People and access](/docs/guide/people-and-access/#permissions-on-a-project-a-folder-a-doc-or-a-play)). The folders inside a folder list above its docs, and a folder's count takes in every doc inside it. Deleting a folder deletes the folders inside it too and moves all their docs to the folder it sat in, or to Main for a top-level one; it never deletes a doc. Main can be renamed and hold folders, but it can't be deleted or moved. Move a doc with **Move to folder** in its row menu, or in the **⋯** menu at the top of the open doc, where each folder reads as its path, such as **Clients / Acme**. Or drag a doc or a folder onto another folder's row (on a touch screen, hold it, then move): the row is outlined while it can take the drop. To put a folder back at the top level, use its menu.

### Lock, clone, archive, and delete

The row menu, on a right-click, also has **Lock**, **Archive**, **Clone**, **Permissions…** for whoever can change the doc's [rules](/docs/guide/people-and-access/#permissions-on-a-project-a-folder-a-doc-or-a-play), and **Delete**.

- **Lock** makes the doc read-only for everyone, people and agents alike, until someone presses **Unlock**. Locking needs `docs:lock`, granted apart from editing. Starting a doc play locks the doc too.
- **Clone** copies the doc and its files into any project where you can write docs.
- **Archive** takes the doc out of the list without deleting it. **Show archived** in the list header's menu swaps the list to the archived docs, each with **Restore** in its row menu, and the menu's button reads **Archived** until you untick it. Archive and Restore need `docs:write`, and the doc page's menu has them too.
- **Delete** moves the doc to the trash, without asking; the toast that says so stays for ten seconds with **Undo** and **Open trash**. Deleting needs `docs:delete`.

### Trash

A deleted doc waits in the trash for 30 days, whole: its text, versions, files, thread, folder, watchers and rules, and the tickets and stacks that link it. Meanwhile it shows nowhere else: not in the list, search, the **@** picker, a ticket's source (which reads **Doc unavailable**), a stack's runbooks or a project export, and a link to it opens as not found. A mention of it shows the words it was written with.

**Trash** at the foot of the docs list, with how many it holds, or in the list header's menu, lists the project's deleted docs you may delete, newest first, each with who deleted it, when, and the day it is deleted for good. **Restore** puts a doc back where it was, links and all; if its folder was deleted meanwhile, it goes to Main and the toast says so. **Delete for good** asks first, then removes the doc with its versions, thread and files; the tickets filed from it keep going, with no source. Both need `docs:delete` on the doc, and nobody without it sees the doc in the trash. Delete for good works only from the web app, signed in as yourself: not with a token, an agent, or while viewing as someone. There's no way to empty the whole trash at once yet. After 30 days the daily cleanup deletes a doc for good on its own.

A doc in the trash still counts toward its project, so a project can't be deleted until its trash is emptied. Agents work the same way, short of the last step: `doc_delete` moves a doc to the trash, `doc_list` with `trash` lists it, and `doc_update` with `restore` brings it back; only a person deletes a doc for good. Over HTTP, `GET /api/docs/trash`, `POST /api/docs/trash/{id}/restore` and `DELETE /api/docs/trash/{id}` do the same.

### History

A doc keeps its versions, and **History** in the doc page's menu shows them. Anyone who can read the doc can open it.

- **What is kept.** A save that changes nothing writes no version. A doc keeps its last 10 versions, plus any named version, which is never dropped. People editing together at the same time write one version per sitting, once the text has had no edits for 5 minutes or the last editor leaves, credited to everyone who edited.
- **The dialog.** The doc as it read is on the left and the **Versions** list is on the right, newest first on a timeline. Each version shows its time, how many words it added and removed, who made it, and the play or agent it came through; a named version leads with its name, and the newest says **Current**. Pick a version to read it next to the one before it: added words are tinted green, removed words are struck through in red, and a bar in the margin marks each changed run of paragraphs (grey for edited, green for added, red for removed). A paragraph added or removed as a whole sits on a tinted band.
- **Stepping through the changes.** The strip above the text names the picked version and the one it is compared with, and counts the changes ("1 of 2 changes"). The arrows beside the count, or the `[` and `]` keys, move to the previous and next change. A version with no changed text says **No text changes**. **As it was** next to **Changes** (in the dialog's header on a narrow window) turns the marks off to read the version as it was. The oldest version kept has nothing before it, so it shows without marks. The list is read when you open the dialog and does not update while it is open.
- **One version.** A doc with only one version shows a small panel saying when it was saved and by whom; older versions appear after the next edit.
- **Restore.** **Restore** names the picked version's time ("Restore 24 Oct 14:00") and saves its title and text again as a new version on top, so nothing in the list is rewritten. It needs `docs:write`, is disabled on the newest version, and a locked doc refuses it.

A ticket has the same dialog under **History** in its menu, for anyone who can read the ticket. The versions are the ticket's description, and **Restore** puts an older description back (it needs `tickets:write`). Between the versions, in time order, each field that changed gets its own line: "Status In progress → Testing", "Labels + security", "Developer None → sam". Hover a line to see who made the change, the play, automation or agent it came through, and when. The last line is **Created**. A ticket keeps its last 100 field changes. Field changes are only shown: they have no **Restore**, and nothing in the list sets a field back, so change a field on the ticket itself.

Docs and tickets share one rule for agents: a save an agent makes on a doc or ticket while a play you started is running on it shows the play's name, such as **Implement with AI**. Any other save an agent makes for you shows as an agent.

### Clarify a doc

When a doc is a rough idea, run **Clarify via AI** on it. The agent reads the doc and asks a round of questions about what it leaves open.

1. Switch the doc to **Questions**. The number beside it counts questions waiting on an answer.
2. Answer, skip, or add your own under **Anything else?**. Anyone who can edit the doc can answer, whenever they like.
3. Press **Continue via AI** for the next round. The agent reads the earlier rounds too.
4. When a round finds no gaps, the agent writes the answers into the doc. Press **Close**, then **To tickets via AI** to cut it into work; once it has, the doc's tickets show there in its place. A closed doc shows a green tick in place of its icon in the doc list, until another round starts.

While **To tickets via AI** runs, a line above the doc counts the tickets it has written so far. When it finishes, the line says how many it wrote, with **Open board** beside it to go and see them. Whoever started the run also gets a notice in their inbox when it ends.

Once no question is waiting, **Update doc via AI** shows beside **Continue via AI**. It asks nothing more: it writes the answers so far into the doc, keeping the authors' words, and puts what's still open under **Open points**. It shows again if someone changes an answer after the doc was written.

The doc keeps its author's words until one of those runs writes it. It's locked only while a round runs.

On the [phone app](/docs/guide/phone-app/) the same **Doc | Questions** switch sits under the doc's title. Answer there the same way; someone who can only read the doc sees the questions and answers but can't change them. Tapping a notice about questions opens the doc on **Questions**; any other way in opens it on **Doc**.

## Tickets

Create a ticket with **New ticket** in a board column, or from a doc so the ticket keeps that doc as its source. Pick a type; its body template fills in the sections to write. A new project's task has **What needs doing**, **Acceptance criteria**, **How to verify** and **Out of scope**; a feature opens with **Why** in place of the first; a bug has **Steps to reproduce**, **Expected result**, **Actual result** and **Screenshots**. Set a **Developer** to build it and a **Tester** to check it, both optional.

The ticket page has everything else. The line under the title shows where the ticket stands, on every tab: its key, its status, whoever acts next (the tester while it sits in a Testing column, otherwise the developer), its first open blocker and two of its pull requests, with a count for the rest. The properties and the sections below sit beside the ticket and its thread; on a narrow window they fold behind **Details** above the tabs.

- **Due date.** Pick a day in the **Due** row of the properties; the **×** in it clears the date. Anyone who can edit the ticket sets or clears it, and anyone who can see the ticket sees it. The date is a plain day with no time or timezone. Agents set it with `due_on` on `ticket_update` (a date as `2026-10-30`, or an empty string to clear it) and find tickets by day with `due_from` and `due_to` on `ticket_list`.
- **Priority.** Pick **Urgent**, **High**, **Normal** or **Low** in the **Priority** row of the properties, or **No priority** to clear it. A ticket starts with none, and existing tickets keep none: a `priority:high` label an earlier import added stays a label. Anyone who can edit the ticket sets it, and each change shows in the ticket's history. Agents set it with `priority` on `ticket_create` and `ticket_update` (`urgent`, `high`, `normal`, `low`, or an empty string to clear it), and `ticket_list` takes `priority` as a list (`""` for none) and returns those tickets highest first, then oldest, unless a query, `next_move` or a due date filter orders the list, which then keeps its own order. Over HTTP it's `PATCH /api/tickets/{id}/priority`, `priority` on `POST /api/tickets`, and `GET /api/tickets?priority=urgent,high`. A Linear import brings each issue's priority into the field, a crash that comes back after its fix is filed as **High**, and an error group that regresses after a deploy raises its ticket to **High** unless someone set it higher.

- **Links.** The **+** adds **Blocked by…**, **Blocks…**, **Parent…**, **Sub-ticket…**, **New sub-ticket…**, **Found in…**, or **Source doc…**. A blocked card shows an icon until every blocker has a merged pull request or is done, but still moves freely; a play on it asks you to confirm. A blocker that merged shows a merge icon, so a ticket can start on its code while the blocker waits in QA.
- **Sub-tickets.** **New sub-ticket…** opens the New ticket dialog with this ticket as the parent. A ticket can have one parent in its own project, and the parent lists its sub-tickets with how many are done, such as **Sub-tickets · 2 of 5 done**; its board card shows the same count. Nesting goes one level deep: a sub-ticket has no sub-tickets of its own, and a parent has no parent. Each keeps its own column, people and blockers, so moving a parent never moves its sub-tickets. The **×** on either row detaches the sub-ticket. Deleting a parent, or moving it to another project, leaves its sub-tickets where they are as top-level tickets. Agents set the parent with `parent_id` on `ticket_create` and `ticket_update` (an empty one detaches), read `parent` and `children` on `ticket_get`, and list one parent's sub-tickets with `parent_id` on `ticket_list`.
- **Development.** Create a branch, or link an existing branch or pull request. A pull request links itself when its title or branch name carries the ticket's key, such as `REF-42 Fix login` or `feature/REF-42-login`, or its description closes it, such as `Fixes REF-42` (closes, fixes or resolves), in any case; a description that only mentions a key, such as "live sync is REF-43", links nothing; the key resolves in the workspace of the project that holds the repository, and a `#42` or a key matching no ticket links nothing. A pull request that links itself also links the branch it merges from, unless it comes from a fork, so the ticket finds that branch's preview. A branch or PR can link to more than one ticket. Point at a linked branch or pull request and press its **×** to unlink it, if you linked the wrong one; that needs permission to change the ticket, and the branch or PR itself is untouched. A pull request that still names the ticket in its title or branch name, or closes it in its description, links itself again the next time GitHub reports it. Agents unlink with `unlink_pr` and `unlink_branch` on `ticket_update`.
- **Reviews.** Each linked pull request with its review state and its CI checks on the newest commit: **checks pending** while a check still runs, **checks failing** once one failed, was cancelled or timed out (it links to that run on GitHub), and **checks passing** when every one passed. A pull request with no checks shows none. Agents read the same on `ticket_get`, as `checks` and `check_runs` on each review.
- **Evidence.** Why the change deserves a merge, in one list: each linked pull request's checks on its newest commit, the newest test result with who recorded it, its screenshots and **Verified by AI** when an agent recorded it, and the newest note an agent left. Each names the commit it was recorded on; once a pull request moves on to a new commit, a test result or note from before it greys out and says **older commit**, so test again or leave a new note. **proven** shows when every pull request's checks pass and the newest test passed and note were both recorded on the current commit. A pull request whose checks were all skipped counts as having none. Deleting the note takes it out. It updates live, and anyone who can read the ticket sees it. Agents read it as `evidence` on `ticket_get`. Results and notes from before this list existed show with no commit. When the newest result is a pass and a pull request has moved on since, a **Passed on an older commit** banner heads the list; it only warns, and nothing moves the ticket.
- **Test history.** Once a ticket has two or more test results, every one is listed under **Evidence**, newest first: pass or fail, who recorded it, **Verified by AI** for an agent, the commit it was recorded on (greyed with **older commit** once the pull request moved on), the deploy it ran against, and what the tester wrote. Results are never edited, and they go with the ticket when it is deleted. Screenshots stay in the ticket's thread. Agents read the list as `tests` in `evidence` on `ticket_get`.
- **Regressions.** A fail recorded right after a pass publishes `ticket.test_regressed`, naming the failed result and the pass before it. A second fail in a row publishes nothing, so each regression is announced once. Nothing acts on it by itself: an automation can subscribe to it, for example to file a bug found in the ticket.
- **Testing.** In a Testing column it shows where to test, with the commit its deploy runs (or **not deployed yet**), and the acceptance criteria, with **Pass** and **Fail**. Nexul records the deploy a result was made against and its commit from where to test at that moment, never from what the tester says; the result's thread message and its **tested on** line under **Evidence** (the commit and the deploy's short id) name it, and a pass made on a deploy of an older commit never makes the ticket **proven**, and agents read them as `deploy_id` and `commit` on `test_target` and on `evidence`. Fail asks for steps to reproduce, the expected and actual results, and a screenshot. It never points at production. A result an agent records through `ticket_test_report` must carry a screenshot, and its note in the thread opens with **Verified by AI**.
- **Thread.** The ticket's conversation, where plays post their runs and agents leave notes. Its three latest lines show under the description, with **Open thread**. It has its own tab beside **Ticket**, under the title; a link that ends in `/thread` opens straight to it. Files posted in the thread are counted under **Attachments**, with a link to them, and a new message moves the ticket's **updated** time.
- **Notes.** Shows once an agent has left a [note](/docs/guide/chat-and-voice/#notes-on-a-ticket) on the ticket: the newest note opens there, and the list beside it opens any other. A link that ends in `/notes` opens straight to it.

A ticket opened inside the Inbox has the same tabs.

### Delete a ticket

The **⋯** in the ticket page's header has **Delete**, for whoever holds `tickets:delete`. The confirm names the ticket. Deleting is permanent: the ticket goes with its labels, links, attachments and thread, and any ticket it blocked is no longer blocked. A ticket page returns to the project's board afterwards; one opened inside the Inbox stays there.

### Bugs

A bug is a ticket of the type named `bug`, and it always says which ticket it was found in. Use **Report a bug** on the ticket page to file one linked to it, or **Report a bug** in the board's add menu, where you can mark the origin unknown. A done ticket is never reopened: a bug found later is a new ticket, listed on the done one under **Found after done**.

### Finished

A ticket is finished once it has at least one merged pull request and none still open, even when the pull request is linked after it merged. Pull requests closed without merging don't count. The default **Ticket finished** automation then moves it to its project's Done status; see [Automations](/docs/guide/automations/#the-defaults).

## Inbox

**Inbox** lists what happened to the tickets, docs, memories and stacks you follow, newest first, in a list with the row you open beside it. Opening a row marks it read. **Unread** at the top right shows only what you haven't read yet, plus the row you have open; **All** shows everything again, and the browser remembers your pick. To put a read row back as unread, so it stays bold and counts in your badge until you come back to it, right-click it and pick **Mark unread**. A doc's notifications share one row, and so do a ticket's, its play runs included; **Mark unread** puts the row's newest one back. Agents use `notification_update` with `unread: true`.

### Needs you

The top of the inbox sorts your open tickets in the workspace by what they wait on, so you can see at a glance where your move is. A ticket is yours when you build it, test it while it sits in a Testing column, or started a play run on it. Each is in one lane at most:

- **Needs you**: a play you started stopped on a question, it is yours to test, or a linked open pull request has a requested change or a failing check.
- **Working**: a play is running on it (or waits on someone else's answer), or its checks are still running.
- **In review**: a linked open pull request waits on a review, or the ticket sits in a review column.
- **To merge** (**Ready to merge** on the board): every linked open pull request is approved and has at least one passing check, and nothing fails or runs. Checks that were all skipped, or none at all, keep it **In review**, as the ticket's Evidence shows no checks for them.

Pick a lane to see its tickets, newest change first, with how many each lane holds. Each row says why it is there. The row opens the ticket, or its **Thread** tab when a play waits on your answer there, and the pull request icon beside it opens the pull request it names. A ticket leaves a lane when the work moves: answer the question, push the fix, merge. Nothing is stored, so a lane is always what the runs, pull requests, checks and reviews say now, and it updates while you look. You only ever see tickets you can open; someone viewing Nexul as you sees your lanes, not theirs.

Agents ask the same thing with `lane` on `ticket_list` (`needs_you`, `working`, `in_review` or `ready_to_merge`, for `next_move` or you), and each ticket says why it is there. Over HTTP, `GET /api/tickets/lanes?lane=` reads one lane of a project (`project_id`) or a workspace (`workspace_id`) with every lane's count.

A stack you watch adds a row when one of its services crashes and another when it comes back; opening the row takes you to the stack. Every reader of a stack watches it unless they turn off **Watching** on its page, see [Watching a stack](/docs/guide/stacks-and-deploys/#watching-a-stack). A second crash while the first row is still unread lifts that row with the newer service's name instead of adding another.

## The board

**Board** shows one project's tickets as columns. You design the columns, but each belongs to one of five stages, in order: backlog, progress, review, testing, done. Plays and automations read the stage, never the column's name, so rename freely. Only done is final.

- Drag a card between columns to change its status.
- Group cards into swimlanes by category, such as a sprint. Dragging a card to another swimlane changes its category.
- The face at the end of a card's key is whoever acts next: the tester while the card sits in a Testing column, otherwise the developer. A grey face means no one is set. Click it to pick someone, or **No one**, without opening the ticket (it needs `tickets:write`).
- An **Urgent** ticket's card has a red double chevron beside its key and a **High** one an amber chevron; Normal, Low and no priority add nothing to the card. When a long key leaves no room on a narrow card, the play, proven and thread marks move to a line of their own under it instead of being cut off.
- **Priority** in the toolbar lists each column highest priority first, then in the order you dragged. While it's on, dragging moves a card to another column or swimlane but can't reorder it inside one. It stays on for you until you turn it off.
- Right-click a card to change its status, developer, tester, due date, priority, labels, category or type without opening it. Each row shows the current value; labels stay open so you can tick several. The same menu opens the ticket, copies its link, and deletes it after asking. Changing properties needs `tickets:write` and deleting needs `tickets:delete`; without them the menu only opens the ticket and copies its link.
- A green shield beside a card's key means the ticket is **proven**: its checks pass and its newest test passed and note were recorded on the current commit (see **Evidence** above).
- A card shows a spinner and how long it's been going beside its key while a play runs on the ticket, or while `@Agent` answers in its thread. Once that turn ends, a pulsing amber dot stays there while something the agent started keeps running in T3 Code, such as a test run it watches or a helper agent. Nexul hears this while the computer's owner has Nexul open.
- **Filter** by category, label, type, status, and priority (**No priority** keeps the tickets without one), or **Search**. **Not blocked** under Blockers hides the cards still waiting on another ticket. **Needs answer** under Plays keeps the tickets whose play stopped on a question for you. **Yours** keeps your tickets in one lane: **Needs you**, **Working**, **In review** or **Ready to merge** (see [Needs you](#needs-you)).
- **Playing** narrows the board to tickets with a play running or waiting on an answer. It shows while at least one is.

### Saved views

**Views**, beside **Create**, keeps a board filter under a name so you don't rebuild it every morning.

- Set the filters and search you want, open **Views**, name the view and **Save view**. It keeps the category, labels, type, columns, priorities, developers, **Not blocked** and the search; **Playing**, **Needs answer**, **Mine to test** and the lanes under **Yours** follow live work, so a view doesn't keep them.
- Pick a view to open it, and pick it again (or **Clear all**) to close it. The open view is in the page's address, so a reload or a shared link opens it too. Each view shows how many tickets it holds for you.
- Change a filter while a view is open and the button says **edited**. **Save current filters** in the view's **⋯** keeps the change; a new name under the list saves it as another view.
- A view is yours alone until you turn on **Shared with the project** in its **⋯** (or when saving), which needs `tickets:write`. Everyone who can read the project then sees it under **Shared with the project**. A view holds filters, not tickets, so each person only ever sees, and counts, the tickets they can open.
- **Rename**, **Shared with the project** and **Delete** are in the view's **⋯**. Only you change your views; a shared view can also be changed or deleted by someone with `projects:write`. Deleting a shared view removes it for everyone.
- If a column, category or type a view names is deleted, the view still opens and shows it as a **Deleted column** (or category, or type) chip that matches nothing; remove the chip and save the view. Deleting the project deletes its views.
- Agents read views too: `project_get` lists the views you see and `ticket_list` runs one by its `view_id`. Over HTTP, `GET /api/tickets?view_id=` runs one, and `/api/ticket-views` lists, saves, changes and deletes them.

Columns, categories, ticket types with their icons and body templates, and label colors are set per project, in the project's **Settings → Statuses**, **Categories**, **Ticket types** and **Labels**. Each row says how many tickets it holds; a column or type that still holds tickets can't be deleted, and its menu says so. **New label** on the Labels page makes a label before any ticket carries it, so it's offered when tagging a ticket; a label no ticket carries can be deleted from its **⋯**. Drag a column to reorder it within its stage, or a category within the list. A color can be any you like: drag on the color square and hue strip, type a hex, or take one of the quick colors (the arrow keys move through them, Enter takes one). It shows as picked in every theme, so check it reads on the palettes your team uses. On a board card a type's icon takes the color you set; a type without one stays gray, except a bug, which is fuchsia.
