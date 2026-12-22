package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// keptToolList answers tools/list with tools encoded once: an SDK server's list never changes, and encoding its schemas
// is nearly all such a request costs.
func keptToolList() sdk.Middleware {
	var once sync.Once
	var kept []byte
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			res, err := next(ctx, method, req)
			list, ok := res.(*sdk.ListToolsResult)
			if err != nil || !ok || !wholeList(req, list) {
				return res, err
			}
			once.Do(func() { kept, err = encode(list.Tools) })
			if len(kept) == 0 {
				return res, err
			}
			return keptTools{list, kept}, nil
		}
	}
}

// wholeList is false for a page that starts at a cursor or ends at one, which holds only some of the tools.
func wholeList(req sdk.Request, list *sdk.ListToolsResult) bool {
	r, ok := req.(*sdk.ListToolsRequest)
	return ok && (r.Params == nil || r.Params.Cursor == "") && list.NextCursor == ""
}

// keptTools is a tools/list result whose tools are already encoded; the fields around them stay the SDK's to set.
type keptTools struct {
	*sdk.ListToolsResult
	tools []byte
}

func (k keptTools) MarshalJSON() ([]byte, error) {
	around := *k.ListToolsResult
	around.Tools = nil
	b, err := encode(around)
	if err != nil {
		return nil, err
	}
	head, last := bytes.CutSuffix(b, []byte("null}"))
	if !last {
		return encode(k.ListToolsResult)
	}
	return append(append(append(make([]byte, 0, len(head)+len(k.tools)+1), head...), k.tools...), '}'), nil
}

// encode is JSON as the SDK writes it, with <, > and & left as they are.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode tools/list: %w", err)
	}
	return bytes.TrimSpace(b.Bytes()), nil
}
