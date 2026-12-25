# A booking page is public and books into its member's calendar

People outside Nexul had to be sent to another product's booking page to get a call with a member, and the call never
showed up in Nexul. Booking needs a page anyone can open, availability the member controls, and invites for both sides.

Decision: each member has one booking page at `/book/<slug>`, served without a sign-in, and every booking on it is an
ordinary meeting on their calendar.

- **The page.** One row per person: its slug (unique on the instance, editable), whether it is online, the workspace its
  calls land in (needs `calendar:write` there), a video link, the address the member's own invites go to, and the
  availability: weekly hours in a timezone, call length, a buffer kept around every meeting, and a notice period. Free
  slots run 30 days ahead, step by the call length from the start of each stretch of hours, and leave out every
  meeting the member organises or hasn't declined in any workspace. A page whose member left its workspace or has a disabled account, or that is
  offline, answers 404. Agents read and change it with `booking_page_get` and `booking_page_update`, which raise the
  tool budget.
- **A booking is a meeting.** The member organises it, alone, with the visitor's name, company, email and note in its
  notes and the page's video link as its link. Voice channels need an account, so a booking never uses one. The
  meeting's events carry `booked_by`, which tells the member in the inbox; a `bookings` row keeps the visitor's details
  and joins the meeting. Cancelling or moving it in Nexul works like any meeting and emails the visitor.
- **The visitor's link.** Cancel and reschedule work from `/book/<slug>/manage/<id>#<token>`. The token is an HMAC of
  the booking id under a key derived from the auth secret, so nothing secret is stored; it travels after the `#` and in
  POST bodies, never in a path a log records.
- **Email.** A new manual connector, Email, holds an SMTP server, checked by signing in before it is saved. Two subscribers
  to the meeting events email the visitor and the member, each once whatever becomes of the other's mail, a text message
  with an iCalendar invite (METHOD REQUEST or CANCEL, the booking id as its UID). Without the connector a booking still
  stands, nothing is sent, and the page says so to the member and never promises the visitor an email.
- **Abuse.** The form carries a hidden field a script fills, and a proof-of-work challenge: the page hands out a signed
  token, the browser finds a nonce whose SHA-256 with it starts with 16 zero bits, and the server accepts each token
  once within the hour. One address books 5 times an hour, and one page takes 20 bookings a day from anyone, which still
  holds behind a proxy that hides addresses. The counts and spent tokens live in memory, so a restart forgets them.

No third-party challenge: it would load another origin's script on a page the instance serves to strangers. A route
named `/book/...` is taken from a workspace with the slug `book`.
