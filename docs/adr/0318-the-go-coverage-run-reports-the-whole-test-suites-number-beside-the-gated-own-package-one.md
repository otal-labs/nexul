# The Go coverage run reports the whole suite's number beside the gated own-package one

Proposed for the owner: the gate's rule is unchanged until the owner picks one of the options below.

`make coverage` has always counted a package only by the tests inside that package (`go test` without `-coverpkg`).
The router and integration tests in `server/cmd` drive every domain through its real entry point, which
`practices/testing.md` names the strongest boundary, yet they add nothing to any `internal/` package's number. `/cmd/` itself is exempt. Master sat
at 80.0 to 80.1% against the 80% floor, and contributors were told to add package-level tests that duplicate
`server/cmd` behaviour tests just so the number counts them.

Since this ADR, every test binary is built with `-coverpkg` over every package (it costs nothing measurable at run
time once compiled: 48.6 s against 49.6 s on the same `server/cmd` shard), and `scripts/ci.sh coverage` prints both
numbers from that one run:

- **Own tests** (gated, as before): a block counts as covered only in its own package's test processes. On the same
  commit this reads 65,275 of 81,087 statements against the old method's 65,272 (80.5%): the same rule.
- **Every package's tests** (printed, not gated): a block counts as covered if any test ran it. It reads **86.8%**.

The packages it moves most, in statements a test elsewhere runs but the package's own tests do not:
`internal/platform/storage` 68.9% → 82.8% (1,671), `internal/tickets` 71.0% → 84.4% (540), `internal/workspace`
64.9% → 81.5% (424), `internal/auth` 75.8% → 84.9% (270), `internal/runner` 83.9% → 88.3% (241), `internal/chat`
73.2% → 82.2% (174). Test-helper packages such as `mailtest`, which only other packages' tests use, go from 0 to
near 100%.

Which number is truer depends on the question asked:

- "Does some test run this line?" The whole-suite number answers it. A line only `server/cmd` reaches really is tested.
- "Does a test assert something about this line?" Neither number answers it. The whole-suite number is the more
  generous of the two: a router test that passes through a repository without checking its result still marks it
  covered. The own-package number is stricter only by accident, because it ignores real behaviour tests too.

Options for the owner:

1. **Keep the own-package gate at 80%** and read the second number as context. This is the current state. Behaviour
   tests at the router keep counting for nothing.
2. **Gate the whole-suite number, at 85%.** That is the current 86.8% less headroom: stricter in absolute terms than today's
   floor, and a behaviour test at the strongest boundary counts wherever it reaches. Recommended: it stops the
   duplicate package tests written only for the number, and it still fails a change that adds code no test runs.
3. Gate both (own 80%, whole 85%). This is the strictest option, and it keeps the incentive to duplicate.

The change for option 2 is one line in `scripts/ci.sh` (the `exit` condition of the coverage summary) and a sentence
in `practices/testing.md` section 1.
