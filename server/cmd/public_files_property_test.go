package main

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
)

// A public page's file answers a stranger exactly when the page itself shows or links it, however else the text names the
// file's id: in code, escaped, as plain words, as the start of a longer id, or on another doc of the site.
func TestPublicFiles_ServedExactlyWhenThePageShowsThem(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, owner := signedInOwner(t, store, svc)
	_, err := store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	guides := mustJSON[docs.Folder](t, callAPI(t, h, http.MethodPost, "/api/docs/folders", owner, `{"project_id":"project-general","name":"Guides"}`))
	newDoc := func(title string) docs.Doc {
		return createDoc(t, h, owner, `{"project_id":"project-general","folder_id":"`+guides.ID+`","title":"`+title+`","body":"soon"}`)
	}
	page, other := newDoc("Page"), newDoc("Other")
	site := "/pub/" + mustJSON[docs.Folder](t, callAPI(t, h, http.MethodPut, "/api/docs/folders/"+guides.ID+"/publication", owner, `{}`)).Public.Site + "/"
	files := []string{uploadFile(t, svc, page.ID), uploadFile(t, svc, page.ID), uploadFile(t, svc, page.ID), uploadFile(t, svc, other.ID)}
	ways := []string{
		"![a](/api/attachments/ID)", "[a file](/api/attachments/ID)", "[![a](/api/attachments/ID)](https://example.com)",
		"`![a](/api/attachments/ID)`", "```\n![a](/api/attachments/ID)\n```", `\![a]\(/api/attachments/ID)`, "/api/attachments/ID",
		"see /files/ID) or /files/ID here", "`/files/ID)`", "![a](/api/attachments/IDx)", "![/files/ID ](https://example.com/a.png)", `[a](https://example.com "/files/ID ")`,
		"</api/attachments/ID>", "<https://nexul.example.com/api/attachments/ID>", "https://nexul.example.com/api/attachments/ID", "[a](https://nexul.example.com/api/attachments/ID#x)", "",
	}
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	shown := regexp.MustCompile(`(?:src|href)="[^"]*/files/([^"/?#]+)"`)
	for round := range 60 {
		// An address of its own each round, so the public pages' rate limit never answers for them.
		open := func(path string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = fmt.Sprintf("198.51.100.%d:1", round+1)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec
		}
		var body []string
		for range 1 + r.IntN(3) {
			body = append(body, strings.ReplaceAll(ways[r.IntN(len(ways))], "ID", files[r.IntN(len(files))]))
		}
		text := strings.Join(body, "\n\n")
		rec := callAPI(t, h, http.MethodPut, "/api/docs/"+page.ID, owner, `{"title":"Page","body":`+jsonString(text)+`}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		shows := open(site + page.ID)
		require.Equal(t, http.StatusOK, shows.Code)
		on := map[string]bool{}
		for _, m := range shown.FindAllStringSubmatch(shows.Body.String(), -1) {
			on[m[1]] = true
		}
		for i, id := range files {
			want := http.StatusNotFound
			if on[id] && i < 3 {
				want = http.StatusOK
			}
			require.Equal(t, want, open(site+page.ID+"/files/"+id).Code, "file %d on a page that says:\n%s", i, text)
		}
	}
}
