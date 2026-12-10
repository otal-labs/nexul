package runner

import "testing"

// FuzzParseDockerStat: a container's line is what docker prints for a name anyone deploying chose, so any line reads
// into a stat inside its caps or none.
func FuzzParseDockerStat(f *testing.F) {
	f.Add(`{"name":"web","cpu":"12.5%","memory":"24.6MiB / 1.9GiB"}`)
	f.Add(`{"name":"x","cpu":"Inf%","memory":"1e300GB / 2GB"}`)
	f.Add(`{"name":"x","cpu":"1e30","memory":"-5MiB / 1kB"}`)
	f.Add(`{"name":"x","cpu":"Inf%","memory":"1MiB / 2GiB"}`)
	f.Fuzz(func(t *testing.T, line string) {
		st, ok := parseDockerStat(line)
		if !ok {
			return
		}
		if st.CPUMillicores < 0 || st.CPUMillicores > maxContainerMillicores || st.MemoryUsed < 0 || st.MemoryUsed > st.MemoryLimit ||
			st.MemoryLimit <= 0 || st.MemoryLimit > maxContainerMemory || st.Name == "" || len(st.Name) > maxContainerNameLen {
			t.Fatalf("stat %+v outside its caps", st)
		}
	})
}
