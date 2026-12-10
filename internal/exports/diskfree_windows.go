package exports

import "math"

// diskFree reports room without asking the file system.
// shortcut: no free-space check on Windows, which runs Nexul only for development; add GetDiskFreeSpaceEx if it ever
// hosts an instance.
func diskFree(string) (uint64, error) { return math.MaxUint64, nil }
