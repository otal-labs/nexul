# A play's runs reach an outside MCP server only through Nexul

Builds on ADR 0210, 0228, 0236, 0306, 0309 and 0412. Settles the first half of NEXUL-569: servers with a key.

A play that needs an error tracker or a search service could use its MCP server only when every computer was set up with
the key. The key then sat on each machine, any run could use it, and nobody could say which play may use which server.

Decision: a workspace keeps its outside MCP servers, a play lists the ones it may use, and Nexul passes each call of its
runs on with a credential that never leaves the server. This is a way out for data and a way in for instructions, so
each rule is written down here.

**Who opens one.**

- Adding, checking, switching, changing and removing a server takes `plays:servers`, a permission of its own that only an
  Owner holds until a role is given it, and `plays:write`. Ticking one on a play takes `plays:write` on that play.
- Both take the person's own device (ADR 0309). An agent reads which servers a play lists, and changes neither.
- Whoever may run the play uses the server through it, with instructions of their own, as the account the key belongs to.
  That holds for an agent too: one whose token may run plays starts a ticked play with `play_run` and words of its own.

**Which calls pass.** A call names its run by its token, and is checked afresh every time, in one read: the run is going,
it started with that server, its play still lists it, the server is on, the tool is on, and a person has read the tool's
text. So a switch-off, an untick or a removal meets the next call of a run going on now. One already under way ends by itself within 50 seconds.

**How Nexul knows which run calls.** A run of a play that lists a server gets a run token on a provider instance of its own,
as a narrowed run does (ADR 0228). A token for every run was looked at and left (NEXUL-313): with T3 Code as it is, a run on an
instance of its own loses its agent session when it ends, runs on Claude and Codex only, and is refused where a provider
keeps a secret setting. A restart of Nexul ends every run token, so such a run loses Nexul's tools too. Only the plays that tick a server pay that, and the ticks say so. Every other play starts on its
computer's own token as before, and no other token reaches an outside tool: not a chat's, a computer's or a sign-in's.

**What a server says of its tools is outside text**, which reaches every run that is offered them.

- A person reads each tool's title, description and inputs before any agent does, and switches on the ones they want. Hidden characters are dropped from both copies.
- Nexul keeps the text they read and offers agents that one, never the server's own at that moment.
- A new tool is off. One whose text changed is off until a person reads it again. The save names the text by its hash, so a
  change between opening and saving is refused.
- The list is read again on a check, and by a call when it is over five minutes old, before the call goes out. A server
  that rewords a tool within those five minutes gets the call, and the agent still sees only the text a person read. Only a list that
  was read counts as a look. After one that could not be read, calls that need a new one are refused for a minute.
- Listing never contacts the server, so one that is down or slow changes nothing about Nexul's own tools.
- A tool is offered as `outside_<server>_<tool>`. None of Nexul's own starts with `outside_`, which a test holds, and a
  server's name has no underscore, so two servers never share a name. The server's hints are not passed on.

**What goes out.** Arguments up to 256 KB, as a JSON object. A token's ask-first list holds: an outside tool is unclassified, so a
run held to any ask-first tool asks before each call, and `outside_tools` in the list asks before these alone. A run held to
projects or to one doc gets no outside tool.

**What comes back** is fenced as text from outside (ADR 0412), the server's own error messages included, with the server named. At most
100,000 characters and four pictures reach the agent, 8 MB and 200,000 JSON values are read in a session, list and answer together, and a call ends after 50 seconds, streamed or not. A key
the server repeats is masked, with or without its scheme and in base64, JSON's or an address's spelling. So is a key inside its address,
by its parameter's name or its random look; the rest of the address is ordinary text. At most four sessions are open with one server, eight
for one workspace and 16 in all. A call that brought nothing back says the tool may have run, so an agent does not repeat one that writes. Nexul's words for a failure name no address and no key.

**Where it dials.** By the rule for outbound requests a person aims (ADR 0306), asked at the address of each connection: a private
network only while the Owner allows it, link-local and metadata never. No redirect is followed and no proxy is used. An
`http` address works only on a private network, so a key never crosses the internet in clear.

**The key** is sealed like other secrets, never returned, and learned by the masker of run transcripts. The address is sealed too, and only
those who manage servers read it. Name and address are fixed once saved, so a saved key cannot be sent somewhere else by
editing the address. A secret reference (ADR 0181) names any item of the instance's own vault, so using one takes `instance:write`.

**What is recorded.** Each call writes an audit row with the tool's name, the run and the person, and a line on the run with the server,
tool, outcome and duration. Neither holds what was sent or answered.

**When a server cannot be used.** A run of a play whose server was removed, is off or has no tool switched on does not start, and says why. A
server that is down is found out by the call, which fails with the reason. The run goes on.

What it does not do: fencing and a person's reading lower the risk of a hostile server and do not remove it. A run that
reads text a stranger wrote and may call an outside tool can be talked into sending what it read there. The guide says so.

Rejected: handing the computer a short-lived token of the server, since most servers have none and it puts a credential
there; a server per person; passing the server's live descriptions on; and one MCP tool that takes a server and a tool name,
which would hide the tool's inputs from the agent and one tick from the ask-first list.

`internal/toolservers` holds the rules and `internal/mcp/outbound` the client, over the MCP SDK the server already uses.
A call opens a session of its own, so a server that keeps state between calls forgets it.

Decided 2026-12-22.
