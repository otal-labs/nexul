package cjk

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWords(t *testing.T) {
	for text, want := range map[string][]string{
		"":                 nil,
		"retry the deploy": {"retry", "the", "deploy"},
		"web/app#12, café": {"web", "app", "12", "café"},
		"调用API失败，重试":       {"调用", "API", "失败", "重试"},
		"二〇二六年 v2":         {"二〇二六年", "v2"},
		"サーバーの再起動!":        {"サーバーの再起動"},
		"로그인이 느려요":         {"로그인이", "느려요"},
	} {
		assert.Equal(t, want, Words(text), text)
	}
}
