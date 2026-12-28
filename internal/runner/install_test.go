package runner

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// fakeSettingsReader is a test double for SettingsReader.
type fakeSettingsReader struct {
	url string
	err error
}

func (f *fakeSettingsReader) GetInstanceURL(context.Context) (string, error) {
	return f.url, f.err
}

func TestInstallDownloadURL(t *testing.T) {
	got, ok := installDownloadURL("https://app.example.com:9443/ignored")
	assert.True(t, ok)
	assert.Equal(t, "https://app.example.com:9443/api/runners/download", got, "its scheme and host, port included")

	for _, unusable := range []string{"", "://not-a-url", "app.example.com"} {
		_, ok := installDownloadURL(unusable)
		assert.False(t, ok, unusable)
	}
}
