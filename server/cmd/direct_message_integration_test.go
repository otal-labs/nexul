package main

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestCreateDM_TheSamePeople_KeepOneConversation: two people who press Message on each other in the same second, or one
// whose list had not loaded, would otherwise split what they write over two conversations with the same name.
func TestCreateDM_TheSamePeople_KeepOneConversation(t *testing.T) {
	parallel(t)
	f := newArchiveFixture(t)
	start := func(by string, with ...string) string {
		dm, err := f.svc.chatSvc.CreateDM(as(by), wsDefault, by, with)
		if assert.NoError(t, err) {
			return dm.ID
		}
		return ""
	}
	started := make([]string, 8)
	var wg sync.WaitGroup
	for i := range started {
		wg.Go(func() {
			people := []string{uOwner, uReader}
			started[i] = start(people[i%2], people[1-i%2])
		})
	}
	wg.Wait()
	for _, id := range started {
		assert.Equal(t, started[0], id)
	}
	group := start(uOwner, uReader, uWriter)
	assert.NotEqual(t, started[0], group, "one more person is another conversation")
	assert.Equal(t, group, start(uWriter, uOwner, uReader))
	assert.Equal(t, start(uOwner), start(uOwner), "notes to self")
}
