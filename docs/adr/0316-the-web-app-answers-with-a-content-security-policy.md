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
- **Tried first without enforcing.** The policy ran report-only over every page the app links to (90 route shapes) at
  768, 1024 and 1440 pixels, with touch and in light mode, then enforced over the same set, with a doc holding a page,
  a diagram and the whiteboard, and a page in chat. Nothing broke.
- **Two reports remain, both harmless.** The sign-in screen's shader library probes for `eval` in a `try` and falls
  back when refused; the whiteboard library lists a CDN as a second source for each of its fonts, which the browser
  checks against the policy though the app's own copy loads first. Both show in the console and block nothing the app
  uses. The schema library's same probe is switched off (`jitless`) before any schema is made.
- **Not sent** with the Vite dev server (it serves its own index), with files under `/assets`, or with the public
  pages under `/pub`, which already answer with a stricter policy of their own (ADR 0255).

Consequences: a new outside script, frame or form target must be named in `webui.PagePolicy`, and a test pins the
script list. A page inside a doc costs one small cached request for its frame's file.
