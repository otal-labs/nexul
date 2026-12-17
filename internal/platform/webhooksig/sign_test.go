package webhooksig

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSign_IsTheHexHMACOfTheBodyUnderTheSecret(t *testing.T) {
	assert.Equal(t, "sha256=b82fcb791acec57859b989b430a826488ce2e479fdf92326bd0a2e8375a42ba4", Sign("secret", []byte("payload")))
	assert.NotEqual(t, Sign("secret", []byte("payload")), Sign("other", []byte("payload")))
	assert.NotEqual(t, Sign("secret", []byte("payload")), Sign("secret", []byte("payload2")))
}
