// Package repohost names the git host a repository is on inside its owner (ADR 0525): "acme" is acme on GitHub, and
// "acme@git.example.com" is acme on the connected host keyed git.example.com, so every table and lookup by owner and name
// tells the two apart. No host allows an @ in an account's name.
package repohost

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
)

// Connector is the connector_id of a repository on a connected host, beside "github".
const Connector = "gitea"

var (
	// plainPath leaves out ~, which stands for a / in a key, and capitals, which a key does not tell apart.
	plainPath = regexp.MustCompile(`^(/[a-z0-9._-]+)+$`)
	hostKey   = regexp.MustCompile(`^([a-z0-9]([a-z0-9._-]*[a-z0-9])?|\[[0-9a-f:.]+\])(:[0-9]{1,5})?(~[a-z0-9._-]+)*$`)
)

// Split is the account and the host's key in owner; key is "" for GitHub.
func Split(owner string) (account, key string) {
	account, key, _ = strings.Cut(owner, "@")
	return account, key
}

// Join is the owner a repository of account on the host keyed key goes by.
func Join(account, key string) string {
	if key == "" {
		return account
	}
	return account + "@" + key
}

// Name is what to call the host of owner in a sentence.
func Name(owner string) string {
	if _, key := Split(owner); key != "" {
		return key
	}
	return "GitHub"
}

// Remote is the repository as T3 Code names the git remote of a checkout of it: host and path, lowercase, with no port.
func Remote(owner, name string) string {
	account, key := Split(owner)
	if key == "" {
		return strings.ToLower("github.com/" + account + "/" + name)
	}
	host, path, _ := strings.Cut(key, "~")
	if i := strings.LastIndex(host, ":"); i > strings.LastIndex(host, "]") {
		host = host[:i]
	}
	if path != "" {
		host += "/" + strings.ReplaceAll(path, "~", "/")
	}
	return strings.ToLower(host + "/" + account + "/" + name)
}

// ConnectorOf is the connector_id a repository of owner is attached with.
func ConnectorOf(owner string) string {
	if strings.Contains(owner, "@") {
		return Connector
	}
	return "github"
}

// Validate takes a GitHub owner and name, or those of a connected host, each a single path segment.
func Validate(owner, name string) error {
	account, key := Split(owner)
	if strings.Contains(owner, "@") && !hostKey.MatchString(key) {
		return fmt.Errorf("%w: the owner names no git host after its @, such as acme@git.example.com", apperrs.ErrInvalid)
	}
	return githubapp.ValidateRepository(account, name)
}

// maxFullName bounds a full name a caller sends to be stored.
const maxFullName = 300

// IsFullName reports whether full is an owner/name Validate takes.
func IsFullName(full string) bool {
	owner, name, ok := strings.Cut(full, "/")
	return ok && len(full) <= maxFullName && Validate(owner, name) == nil
}

// ParseAddress is the base address of a host a person typed, with its key: the hostname and any port of its own, then its
// path with each / as ~. A path that could spell another's key is refused, so no two addresses share one.
func ParseAddress(raw string) (address, key string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", "", badAddress("must start with https:// or http://")
	}
	if why := whyNoAddress(u); why != "" {
		return "", "", badAddress(why)
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	address, key = u.Scheme+"://"+host, host
	switch port := u.Port(); {
	case port != "" && port != map[string]string{"https": "443", "http": "80"}[u.Scheme]:
		address, key = address+":"+port, key+":"+port
	case u.Scheme == "http":
		// Said in the key alone, so http and https on one name are two hosts.
		key += ":80"
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	if path != "" && (!plainPath.MatchString(path) || strings.Contains(path, "..")) {
		return "", "", badAddress("may have a path of lowercase letters, digits, dots, - and _ only")
	}
	key += strings.ReplaceAll(path, "/", "~")
	if !hostKey.MatchString(key) {
		return "", "", badAddress("must name a host")
	}
	return address + path, key, nil
}

func whyNoAddress(u *url.URL) string {
	switch {
	case (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "":
		return "must start with https:// or http://"
	case u.User != nil:
		return "must hold no user name or password; the token has its own field"
	case u.RawQuery != "" || u.Fragment != "":
		return "must hold nothing after its path"
	}
	return ""
}

func badAddress(why string) error {
	return fmt.Errorf("%w: the address %s, such as https://git.example.com", apperrs.ErrInvalid, why)
}
