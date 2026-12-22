package auth

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Setup codes, connect codes and client registrations all count here.
func TestFailureLimiter_CountsAnIPv6NetworkAsOne(t *testing.T) {
	l, now := newFailureLimiter(2, time.Minute), time.Unix(1_000_000, 0)
	l.fail("2001:db8:1:2::a", now)
	assert.False(t, l.blocked("2001:db8:1:2::b", now))
	l.fail("2001:db8:1:2::b", now)
	assert.True(t, l.blocked("2001:db8:1:2::c", now))
	assert.False(t, l.blocked("2001:db8:1:3::a", now))
	assert.False(t, l.blocked("2001:db8:1:2::c", now.Add(time.Minute)))
}

func TestPasskeyCeremonies_CountAnIPv6NetworkAsOne(t *testing.T) {
	c, now := newPasskeyCeremonies(), time.Unix(1_000_000, 0)
	for i := range passkeyCeremoniesPerAddress {
		_, err := c.put(now, passkeyCeremony{addr: fmt.Sprintf("2001:db8:1:2::%x", i+1)})
		require.NoError(t, err)
	}
	_, err := c.put(now, passkeyCeremony{addr: "2001:db8:1:2::ffff"})
	require.ErrorContains(t, err, "try again in 5 minutes")
	_, err = c.put(now, passkeyCeremony{addr: "2001:db8:1:3::1"})
	require.NoError(t, err, "the next network has its own")
}
