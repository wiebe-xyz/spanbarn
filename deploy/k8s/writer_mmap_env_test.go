package k8s

import "testing"

// The writer was OOM killed with 2.37 GB of mapped file memory (#641). Its mmap
// sizes are off in production, and in staging so that the same read path runs
// there first.
func TestWriterRunsWithoutMmap(t *testing.T) {
	for _, path := range []string{"production/patch-resources.yaml", "staging/patch-resources.yaml"} {
		got := map[string]string{}
		for _, c := range readPodEnv(t, path).Spec.Template.Spec.Containers {
			for _, e := range c.Env {
				got[e.Name] = e.Value
			}
		}
		for _, name := range []string{"SPANBARN_SQLITE_MMAP_MB", "SPANBARN_SQLITE_RO_MMAP_MB"} {
			if got[name] != "0" {
				t.Errorf("%s: %s = %q, want \"0\"", path, name, got[name])
			}
		}
	}
}
