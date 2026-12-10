# A chat message may run an HTML page on the reader's click

ADR 0180 lets a doc run an `html-page` fence as a sandboxed page. An agent answering in chat with numbers could still
only post a table. Chat now runs the same fence, in the same frame (`HtmlPageFrame`, `client-core/htmlPage`), with three
rules a doc does not need.

- **Run on click, never on its own.** A page may load from the internet, and so tells its author's servers who read
  it. Chat never loads a foreign URL by itself (only attachment images render), so a page shows as a card with **Run**,
  and nothing loads until a reader presses it or opens it full width. This also keeps a long channel from starting
  dozens of frames. Auto-running was rejected for that reason; a per-channel switch can come later if people ask.
- **Only a member's message or the Agent's reply.** A bot's, a webhook's, a mailed or an external message is a
  stranger's text: its fence stays a code block with nothing to run, so a stranger can't put a convincing sign-in page
  one click away inside the app. A member posting through MCP or T3 is still a member.
- **Capped in the stream.** In the conversation the frame stops at 560px and the page scrolls inside it; **Open full
  width** shows it whole in a dialog. There is no limit on pages per message: each costs nothing until it runs.

The sandbox is unchanged and reviewed for this: `sandbox="allow-scripts"` over `srcdoc` without `allow-same-origin`
gives the page an opaque origin. The session is a bearer token in the app's own storage, never a cookie, so the page
can read no storage or cookie of the app's origin, cannot reach the parent document, and an `/api` call from it carries
no session. It opens no popup, submits no form and cannot navigate the app; height and link messages are accepted only
from its own frame. **Save to doc** opens New doc with the page as the body, so it becomes an ordinary doc page under
ADR 0180. The phone shows the fence as code until its own card ships.
