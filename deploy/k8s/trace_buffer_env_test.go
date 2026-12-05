package k8s

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

const traceBufferTTLKey = "SPANBARN_TRACE_BUFFER_TTL_SECONDS"

type podEnv struct {
	Spec struct {
		Template struct {
			Spec struct {
				Containers []struct {
					Name    string `yaml:"name"`
					EnvFrom []struct {
						ConfigMapRef struct {
							Name string `yaml:"name"`
						} `yaml:"configMapRef"`
					} `yaml:"envFrom"`
					Env []struct {
						Name      string `yaml:"name"`
						Value     string `yaml:"value"`
						ValueFrom struct {
							ConfigMapKeyRef struct {
								Name string `yaml:"name"`
								Key  string `yaml:"key"`
							} `yaml:"configMapKeyRef"`
						} `yaml:"valueFrom"`
					} `yaml:"env"`
				} `yaml:"containers"`
			} `yaml:"spec"`
		} `yaml:"template"`
	} `yaml:"spec"`
}

func readPodEnv(t *testing.T, path string) podEnv {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var d podEnv
	if err := yaml.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// The trace buffer TTL is built in the reader pod (rootless traces wait it) and
// in the writer. The configmap setting reached only the writer once, because the
// reader takes no configmap envFrom, and rootless traces kept waiting 600 s while
// the setting read back as 90. Both pods must read the key from the configmap.
func TestBothPodsReadTheTraceBufferTTLFromTheConfigMap(t *testing.T) {
	var cm struct {
		Data map[string]string `yaml:"data"`
	}
	raw, err := os.ReadFile("base/configmap.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &cm); err != nil {
		t.Fatal(err)
	}
	if cm.Data[traceBufferTTLKey] == "" {
		t.Fatalf("configmap has no %s", traceBufferTTLKey)
	}

	writer := readPodEnv(t, "base/deployment.yaml").Spec.Template.Spec.Containers
	if len(writer) == 0 {
		t.Fatal("writer has no container")
	}
	fromConfigMap := false
	for _, ef := range writer[0].EnvFrom {
		if ef.ConfigMapRef.Name == "spanbarn-config" {
			fromConfigMap = true
		}
	}
	if !fromConfigMap {
		t.Errorf("writer takes no envFrom of spanbarn-config, so it never sees %s", traceBufferTTLKey)
	}

	reader := readPodEnv(t, "base/deployment-ingest.yaml").Spec.Template.Spec.Containers
	if len(reader) == 0 {
		t.Fatal("reader has no container")
	}
	named := false
	for _, e := range reader[0].Env {
		ref := e.ValueFrom.ConfigMapKeyRef
		if e.Name == traceBufferTTLKey && ref.Name == "spanbarn-config" && ref.Key == traceBufferTTLKey {
			named = true
		}
	}
	if !named {
		t.Errorf("reader does not read %s from spanbarn-config", traceBufferTTLKey)
	}
}
