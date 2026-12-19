# A chat message may run an HTML page on the reader's click

ADR 0180 lets a doc run an `html-page` fence as a sandboxed page. An agent answering in chat with numbers could still
only post a table. Chat now runs the same fence, in the same frame (`HtmlPageFrame`, `client-core/htmlPage`), with three
rules a doc does not need.

- **Run on click, never on its own.** A page may load from the internet, and so tells its author's servers who read
  it. Chat never loads a foreign URL by itself (only attachment images render), so a page shows as a card with **Run**,
  and nothing loads until a reader presses it or opens it full width. This also keeps a long channel from starting
  dozens of frames. Auto-running was rejected for that reason; a per-channel switch can come later if people ask.
- **Only a member's post or the Agent's reply, labelled.** One predicate, `mayOfferPages` in `client-core/chat`, decides
  it for web and phone: a message stored as the member's own (typed, posted with their token or by an automation, or
  relayed from a harness) and the Agent's reply offer Run; a bot's, a webhook's, a mailed, an external or a system
  message keeps its fence as a code block. Neither kind is proof a person typed the page, and a page can imitate
  anything inside its frame, including a sign-in form. The defence is around the frame, not in it: the card and the
  full-width dialog say "Page from <name>" or "Page from the Agent" and that Nexul never asks for a password or a code
  inside a page, in app markup the page can't draw over; the page runs only on click; the chat frame gets no
  `allow="fullscreen"`, so it can never cover the app; and its origin is sealed.
- **A quoted page stays text.** A fence inside a `~~~` fence or an indented block is quoted, so it never becomes a
  card.
- **Capped in the stream.** In the conversation the frame stops at 560px and the page scrolls inside it; **Open full
  width** shows it whole in a dialog. There is no limit on pages per message: each costs nothing until it runs.

The sandbox is unchanged and reviewed for this: `sandbox="allow-scripts"` over `srcdoc` without `allow-same-origin`
gives the page an opaque origin. The session is a bearer token in the app's own storage, never a cookie, so the page
can read no storage or cookie of the app's origin, cannot reach the parent document, and an `/api` call from it carries
no session. It opens no popup, submits no form, cannot navigate the app or go fullscreen; height and link messages are accepted
only from its own frame. It can still load from and send to any host, as a doc's page can: what a reader types into a
page reaches whoever wrote it. **Save to doc** opens New doc with the page as the body, so it becomes an ordinary doc page under
ADR 0180. The phone shows the same messages' pages as a card that runs on a tap in its WebView, capped at the same height, with the source behind Show code, and opens a link from the page only within a second of the reader touching it; Open full width and Save to doc stay on the web.
