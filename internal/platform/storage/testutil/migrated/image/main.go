// Command image writes the migrated test database once for a whole test run: image <path>.
package main

import (
	"log"
	"os"

	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: image <path>")
	}
	if err := migrated.Build(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
