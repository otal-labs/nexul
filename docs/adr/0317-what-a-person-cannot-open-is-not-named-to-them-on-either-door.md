# What a person cannot open is not named to them, on either door

A sweep of every HTTP route and every MCP tool, as eighteen kinds of caller against objects marked so that any answer
carrying one could be traced, found the same shape several times: the thing itself answered not found, and a side
path still named it.

Decision: an answer never carries anything of an object its caller cannot open, and a refusal for it reads as the
refusal for an id that does not exist.

- **Mention chips.** Resolving a reference (`POST /api/mentions/resolve`, `mention_search` with `refs`) leaves out a
  ticket or a doc the caller cannot open, exactly as it leaves out one that no longer exists. That holds for an account
  outside the workspace, a member who is not in the project, a folder's or a doc's Deny, and a doc in the trash. The
  clients already draw a reference with no chip as locked and inert, from the label stored in the text that mentions
  it, which its reader may read anyway. `can_open` stays in the answer and is always true.

Supersedes ADR 0148 in part: its locked pill no longer shows a doc's current title, or a ticket's title, status and
developer, across the project line. The pill itself, the lock and "You don't have access" stand.

Rejected: a chip with `can_open: false` and no title, which still tells an id that exists from one that does not.

Decided 2026-12-10.
