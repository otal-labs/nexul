package main

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestPublicPages_SavedTwiceAtOnce_HaveOneAddressAndNeverAnOldOne: two people who switch a page on together are both given
// the address that works, and a title saved at the moment the page is switched off does not bring its old address back.
func TestPublicPages_SavedTwiceAtOnce_HaveOneAddressAndNeverAnOldOne(t *testing.T) {
	t.Parallel()
	_, store, svc := newRouter(t)
	owner, _ := signedInOwner(t, store, svc)
	statusStacks(t, store)
	const project = "project-general"
	saves := map[string]func(title string, public bool) (string, error){
		"status page": func(title string, public bool) (string, error) {
			p, err := svc.deploySvc.SaveStatusPage(identitytest.OwnDevice(onDevice(owner)), project,
				deploy.StatusPageInput{Title: title, Public: public, Stacks: []deploy.StatusPageStack{{StackID: "stack-site", Name: "Website"}}})
			if err != nil {
				return "", err
			}
			return p.Site, nil
		},
		"intake form": func(title string, public bool) (string, error) {
			f, err := svc.ticketsSvc.SaveIntakeForm(identitytest.OwnDevice(onDevice(owner)), project, tickets.IntakeFormInput{Title: title, Public: public})
			if err != nil {
				return "", err
			}
			return f.Site, nil
		},
		"feedback board": func(title string, public bool) (string, error) {
			b, err := svc.ticketsSvc.SaveFeedbackBoard(identitytest.OwnDevice(onDevice(owner)), project, tickets.BoardInput{Title: title, Public: public})
			if err != nil {
				return "", err
			}
			return b.Site, nil
		},
	}
	for page, save := range saves {
		t.Run(page, func(t *testing.T) {
			atOnce := func(firstPublic, secondPublic bool) [2]string {
				var sites [2]string
				var wg sync.WaitGroup
				for i, public := range []bool{firstPublic, secondPublic} {
					wg.Go(func() {
						var err error
						sites[i], err = save([]string{"Acme", "Acme again"}[i], public)
						assert.NoError(t, err)
					})
				}
				wg.Wait()
				return sites
			}
			for range 20 {
				_, err := save("Acme", false)
				require.NoError(t, err)
				on := atOnce(true, true)
				require.Equal(t, on[0], on[1], "both are given the one address")
				atOnce(false, true)
				now, err := save("Acme", true)
				require.NoError(t, err)
				require.NotEqual(t, on[0], now, "the address that was taken away is back")
			}
		})
	}
}
