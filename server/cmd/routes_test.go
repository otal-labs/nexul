package main

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

func TestMountGateway_RequiresTrackedAPIRoutes(t *testing.T) {
	t.Parallel()
	require.Panics(t, func() {
		mountGateway(httpx.NewServeMux(), "/api/untracked", http.NewServeMux())
	})
}
