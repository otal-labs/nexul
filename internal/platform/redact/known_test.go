package redact

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestForget_DropsOnlyWhatItIsGivenAndFreesItsPlace(t *testing.T) {
	k := newKnownSet()
	k.learn("first-secret-value-0001")
	k.learn("other-secret-value-0002")
	v := "first-secret-value-0001"
	k.drop(learnedRef{uint32(k.hash(v) >> 32), k.mac(v)})
	k.drop(learnedRef{uint32(k.hash(v) >> 32), k.mac(v)})
	assert.Empty(t, k.find("is first-secret-value-0001 here", nil))
	assert.Len(t, k.find("is other-secret-value-0002 here", nil), 1)
	assert.Len(t, k.order, 1)
}
