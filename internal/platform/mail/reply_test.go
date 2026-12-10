package mail_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/mail"
)

func TestReplyText_CutsTheQuoteEachClientWritesAndKeepsWhatItCannotPlace(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"gmail": {
			in:   "Fixed on my side.\n\nOn Thu, 10 Dec 2026 at 09:00, Acme <tickets@example.com> wrote:\n> Reply above this line\n> Unread: Printer on fire",
			want: "Fixed on my side.",
		},
		"gmail wrapping the attribution": {
			in:   "Fixed.\n\nOn Thu, 10 Dec 2026 at 09:00, Acme Notifications <\ntickets@example.com> wrote:\n\n> Unread: Printer on fire",
			want: "Fixed.",
		},
		"apple mail and a phone signature": {
			in:   "Will look tonight\n\nSent from my iPhone\n\nOn 10 Dec 2026, at 09:00, Acme <tickets@example.com> wrote:\n\n> Unread",
			want: "Will look tonight",
		},
		"outlook": {
			in:   "Agreed, ship it.\r\n\n________________________________\nFrom: Acme <tickets@example.com>\nSent: Thursday, December 10, 2026 9:00 AM\nSubject: Unread",
			want: "Agreed, ship it.",
		},
		"outlook header without a rule": {
			in:   "Agreed.\n\nFrom: Acme <tickets@example.com>\nDate: Thursday, December 10, 2026\nTo: alice@example.com",
			want: "Agreed.",
		},
		"a client that quotes with no attribution": {
			in:   "Done.\n\n> Reply above this line to comment\n> Unread: Printer on fire\n> Open your inbox",
			want: "Done.",
		},
		"german": {
			in:   "Erledigt.\n\nAm 10.12.2026 um 09:00 schrieb Acme <tickets@example.com>:\n> Unread",
			want: "Erledigt.",
		},
		"a signature": {
			in:   "Thanks\n-- \nAlice Example\nAcme Corp",
			want: "Thanks",
		},
		"no quote at all": {
			in:   "Line one\n\n> I quote someone mid-reply\nand answer them",
			want: "Line one\n\n> I quote someone mid-reply\nand answer them",
		},
		"bottom-posted": {
			in:   "On Thu, 10 Dec 2026 at 09:00, Acme <tickets@example.com> wrote:\n> --- Reply above this line ---\n> Unread: Printer on fire\n\nOn it now.\n-- \nAlice",
			want: "On it now.",
		},
		"inline": {
			in:   "On Thu, 10 Dec 2026 at 09:00, Acme <tickets@example.com> wrote:\n> Is it fixed?\nYes.\n> Who did it?\nBob did.",
			want: "Yes.\nBob did.",
		},
		"its own text naming the marker": {
			in:   "Where is the Reply above this line text? Fixed anyway.\n\nOn Thu, 10 Dec 2026 at 09:00, Acme <tickets@example.com> wrote:\n> Unread",
			want: "Where is the Reply above this line text? Fixed anyway.",
		},
		"italian": {in: "Fatto.\n\nIl giorno 10 dic 2026, alle ore 09:00, Acme <tickets@example.com> ha scritto:\n> Unread", want: "Fatto."},
		"dutch":   {in: "Gedaan.\n\nOp 10 dec 2026 om 09:00 schreef Acme <tickets@example.com>:\n> Unread", want: "Gedaan."},
		"portuguese": {
			in:   "Feito.\n\nEm qui., 10 de dez. de 2026 às 09:00, Acme <tickets@example.com> escreveu:\n> Unread",
			want: "Feito.",
		},
		"a german outlook header, which names the member's address": {
			in:   "Erledigt.\n\nVon: Acme <tickets@example.com>\nGesendet: Donnerstag, 10. Dezember 2026 09:00\nAn: alice@example.com\nBetreff: Unread",
			want: "Erledigt.",
		},
		"a forwarded mail": {
			in:   "See below.\n\n---------- Forwarded message ---------\nFrom: Acme <tickets@example.com>\nDate: Thu, 10 Dec 2026\nTo: alice@example.com",
			want: "See below.",
		},
		"an outlook quote with nothing above it": {
			in:   "From: Acme <tickets@example.com>\nSent: Thursday, December 10, 2026\nTo: alice@example.com\n\nUnread: Printer on fire",
			want: "",
		},
		"a reply that only quotes": {
			in:   "On Thu, 10 Dec 2026 at 09:00, Acme <tickets@example.com> wrote:\n> Unread",
			want: "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, mail.ReplyText(tc.in))
		})
	}
}
