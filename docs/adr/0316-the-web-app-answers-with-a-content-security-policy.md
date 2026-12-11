# The web app answers with a Content-Security-Policy

The web app's page was served with no Content-Security-Policy, so one missed escape anywhere in it would have run a
stranger's script with the reader's session, and any site could frame the app. Text that strangers write now reaches
members' screens from several doors (mail, forms, boards, synced issues, bots), which makes that one mistake likelier.

Decision: the server sends a policy with the app's page, enforced, and a doc's HTML page moves to a frame with a policy
of its own.

- **The app's page.** `default-src 'self'`. Scripts come only from the app's own files, plus the index's inline theme
  script by its SHA-256 (computed from the embedded index when the server starts, so it can never drift) and the
  booking page's captcha host. No inline script, no `eval`. `object-src 'none'`, `base-uri 'self'`,
  `frame-ancestors 'none'`.
- **What stays open, and why.** Styles allow `'unsafe-inline'`: the editor, diagrams and the whiteboard write style
  elements at run time. Images load from anywhere, as a doc shows them. `connect-src` names schemes, not hosts,
  because voice connects to whatever LiveKit address the instance is given. `form-action` allows `https:` because
  setup posts the App's manifest to GitHub or a GitHub Enterprise address. The policy's job is scripts and framing;
  these can narrow later without touching it.
- **HTML pages.** A frame written inline (`srcdoc`) inherits its parent's policy, which would stop every page's script.
  A page's frame now loads the file `/html-page-frame.html`, which answers `sandbox allow-scripts; frame-ancestors
  'self'` and no source list, then asks its host for its page and becomes it. The page still runs on an opaque origin
  with no reach into the app, may load from anywhere as before, and the file is sealed even when opened directly. The
  phone app is unchanged: its WebView has no parent policy.
- **The frame's file trusts no header.** Its first act on a message is to stop unless its own origin is opaque. Were
  its policy header missing (a proxy that replaces it, a server that sends none), a page framing the file from
  another site could otherwise answer its request and run script on the app's origin, beside the reader's session. The
  Vite dev server sends the same header for the file, so the debug stack is sealed as production is.
- **Tried first without enforcing.** The policy ran report-only over every page the app links to (90 route shapes) at
  768, 1024 and 1440 pixels, with touch and in light mode, then enforced over the same set, with a doc holding a page,
  a diagram and the whiteboard, and a page in chat. Nothing broke.
- **Two reports remain, both harmless.** The sign-in screen's shader library probes for `eval` in a `try` and falls
  back when refused; the whiteboard library lists a CDN as a second source for each of its fonts, which the browser
  checks against the policy though the app's own copy loads first. Both show in the console and block nothing the app
  uses. The schema library's same probe is switched off (`jitless`) before any schema is made.
- **Refusals are reported.** The policy names a `report-to` endpoint, the route crash reports already use
  (`POST /api/browser-reports`). A refusal is one warning line in the instance's logs per kind, with its count: the
  directive, what was refused cut to its origin, and the page's and script's paths without their queries. An upload
  (at most 64 KiB, behind the public gate) writes at most five lines and all uploads together one every two seconds, so the public route is no way to fill the
  log. The two expected refusals below are left out. Only browsers with the Reporting API send them, and only from an
  https origin: an instance reached over plain http reports nothing, and a browser's own upload was not observed
  while this was built (the handler was fed a report in the documented shape).
- **Not sent** with the Vite dev server's index (it serves its own), with files under `/assets`, with the pages the
  server writes itself (`/auth` callbacks and errors, the OAuth answers, `/openapi.json`), or with the public pages
  under `/pub`, which already answer with a stricter policy of their own (ADR 0255).
- **Turning it off.** There is no setting. An operator who must (an embedding portal, a script their proxy injects)
  replaces or removes the header at their own proxy. That is safe for the frame's file because of the origin check
  above; it gives up everything else this policy does.
- **Never run under it.** Firefox and Safari (checked in Chromium only), the desktop shell and the phone app's
  WebView, and a PDF attachment's preview, which a headless browser does not draw.

Consequences: a new outside script, frame or form target must be named in `webui.PagePolicy`, and a test pins the
script list. A page inside a doc costs one small cached request for its frame's file.
