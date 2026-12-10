package roles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TestOwnerOnly_ANewPermissionIsOwnerOnlyAndNoMigrationGrantsIt holds the rule that a new permission widens no stored
// role: every action outside the list that predates the rule is Owner-only, no template grants an Owner-only action,
// and no migration names one, so only the Owner role holds it until an Owner grants it by hand.
func TestOwnerOnly_ANewPermissionIsOwnerOnlyAndNoMigrationGrantsIt(t *testing.T) {
	before, err := os.ReadFile(filepath.Join("testdata", "actions_before_owner_only_rule.txt"))
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Fields(string(before))
	for _, info := range permissions.Catalog() {
		if !slices.Contains(old, string(info.Value)) && !slices.Contains(ownerOnly, info.Value) {
			t.Errorf("%s is a new permission: add it to ownerOnly, so it is the Owner's until granted by hand", info.Value)
		}
	}
	for _, a := range ownerOnly {
		if administrator().Has(a) {
			t.Errorf("the Administrator template grants Owner-only %s", a)
		}
	}
	migrations, err := filepath.Glob(filepath.Join("..", "platform", "storage", "migrations", "*.sql"))
	if err != nil || len(migrations) < 100 {
		t.Fatalf("read the migrations: %v (%d)", err, len(migrations))
	}
	for _, file := range migrations {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range ownerOnly {
			if strings.Contains(string(src), "'"+string(a)+"'") || strings.Contains(string(src), `"`+string(a)+`"`) {
				t.Errorf("%s names Owner-only %s; a migration grants it to no stored role", filepath.Base(file), a)
			}
		}
	}
}
