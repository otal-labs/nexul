package secretscan

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestScanDiffs_CodeThatIsNoSecret holds the scan's rules for code: an expression, a reference, an example value, a
// slug, or a key header in prose is no finding; a literal value is, whatever symbols it holds.
func TestScanDiffs_CodeThatIsNoSecret(t *testing.T) {
	cases := []struct {
		line string
		want int
	}{
		{`req.Header.Set("Authorization", "Bearer " + accessTokenFromStore)`, 0},
		{`dsn := "postgres://app:password@db/app"`, 0},
		{`password=os.Getenv("DB_PASSWORD")`, 0},
		{`API_KEY=${API_KEY}`, 0},
		{`api_key: "<your-api-key-goes-here>"`, 0},
		{`aws_access_key_id = ` + "AKIA" + `IOSFODNN7EXAMPLE`, 0},
		{`git switch -c sk-fix-login-redirect-page`, 0},
		{`Paste the -----BEGIN RSA ` + `PRIVATE KEY----- line too.`, 0},
		{`token: "` + "gh" + `p_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`, 0},
		{`DATABASE_URL=postgres://app:s3cretPw9x@db/app`, 1},
		// Real values carry +, /, $, & and , as often as not: a base64 key, a bearer token, a URL password, a passphrase.
		{`AWS_SECRET_ACCESS_KEY=q8Zr3TnVb+Yh1LmKp/9WxDs2EfGu7JcAeN4oQiR0`, 1},
		{`curl -H "Authorization: Bearer Zm9vYmFy+c2VjcmV0/dG9rZW4xMjM0NTY="`, 1},
		{`dsn = "postgres://admin:S3cr+tPa55word@db.acme.test/app"`, 1},
		{`DB_PASSWORD=Tr0ub4dor&3$horse`, 1},
		{`DB_PASSWORD=$(cat /run/secrets/db1)`, 0},
	}
	for _, c := range cases {
		got := scanDiffs([]FileDiff{{Path: "app/config.go", Patch: "@@ -0,0 +1 @@\n+" + c.line}})
		assert.Len(t, got.found, c.want, c.line)
	}
}

func TestScanDiffs_ReadsNoMoreThanTheBudget(t *testing.T) {
	var diffs []FileDiff
	for i := range maxFiles + 20 {
		diffs = append(diffs, FileDiff{Path: fmt.Sprintf("src/f%d.go", i), Patch: "@@ -0,0 +1 @@\n+x := 1"})
	}
	diffs = append(diffs, FileDiff{Path: "src/huge.txt", Patch: "@@ -0,0 +1 @@\n+" + strings.Repeat("a", maxPatch)}, FileDiff{Path: "vendor/x.go", Patch: "@@ -0,0 +1 @@\n+y"})
	assert.Equal(t, 21, scanDiffs(diffs).unread, "files past the count and the one past the byte cap; vendored ones are skipped uncounted")
}

func TestAddedRuns_KeepsTheNewFilesLineNumbers(t *testing.T) {
	runs := addedRuns("@@ -5,3 +7,4 @@ func main() {\n ctx\n-old\n+one\n+two\n ctx\n\\ No newline at end of file\n@@ -20 +22 @@\n+three")
	assert.Equal(t, []run{{8, "one\ntwo"}, {22, "three"}}, runs)
}

// TestExcerpt_HoldsNoSecretBesideTheMatch: an excerpt keeps 20 characters either side of the masked match, and a second
// secret on the line that no shape knows, or a value's tail past a backslash, is not stored.
func TestExcerpt_HoldsNoSecretBesideTheMatch(t *testing.T) {
	access, secret := "AKIA"+"Q7WE2RT9YU4IO1PA", "wJalrXUtnFEMIK7MDENGbPxRfiCYq8Zr3TnVb9Kz"
	cases := []struct {
		line   string
		absent []string
	}{
		{`creds = ("` + access + `", "` + secret + `")`, []string{access, "wJalr", "Yq8Zr"}},
		{`PASSWORD=Kq81Zm27Xv\tailpart99 # set by ops`, []string{"Kq81Zm27Xv", "tailpart99"}},
	}
	for _, c := range cases {
		got := scanDiffs([]FileDiff{{Path: "app/config.py", Patch: "@@ -0,0 +1 @@\n+" + c.line}})
		if !assert.Len(t, got.found, 1, c.line) {
			continue
		}
		ex := got.found[0].Excerpt
		assert.LessOrEqual(t, len(ex), len("[masked secret]")+2*20+2*len("…"), ex)
		for _, a := range c.absent {
			assert.NotContains(t, ex, a, c.line)
		}
	}
}

func TestScanDiffs_CapsAPathAt512(t *testing.T) {
	long := strings.Repeat("d/", 400) + "key.env"
	got := scanDiffs([]FileDiff{{Path: long, Patch: "@@ -0,0 +1 @@\n+GITHUB_TOKEN=" + "gh" + "p_Q7wE2rT9yU4iO1pA6sD3fG8hJ5kL0zX2cV7b"}})
	require.Len(t, got.found, 1)
	assert.LessOrEqual(t, len(got.found[0].Path), 512)
}

// TestScanDiffs_ALineThatIsNotUTF8AroundASecretIsScannedWithoutAPanic: a pushed line is anyone's bytes, and the
// excerpt's cut stepped to a character's start past either end of a side that held none, which stopped the server.
func TestScanDiffs_ALineThatIsNotUTF8AroundASecretIsScannedWithoutAPanic(t *testing.T) {
	junk := strings.Repeat("\x87", 40)
	for name, line := range map[string]string{
		"before the secret": junk + "sk-00000000001000000002",
		"after the secret":  "sk-00000000001000000002 " + junk,
	} {
		got := scanDiffs([]FileDiff{{Path: "a.txt", Patch: "@@ -0,0 +1 @@\n+" + line}})
		require.Len(t, got.found, 1, name)
		assert.NotContains(t, got.found[0].Excerpt, "00000000001000000002", name)
	}
}
