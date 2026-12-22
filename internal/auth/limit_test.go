package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
