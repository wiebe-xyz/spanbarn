package retention

import (
	"reflect"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// The repository satisfies the union and every phase on its own.
var (
	_ Repository          = (*repository.Repository)(nil)
	_ SpanLifecycleRepo   = (*repository.Repository)(nil)
	_ ExpiredRowsRepo     = (*repository.Repository)(nil)
	_ SignalRetentionRepo = (*repository.Repository)(nil)
	_ RollupTierRepo      = (*repository.Repository)(nil)
	_ ProjectCapRepo      = (*repository.Repository)(nil)
)

func phaseTypes() map[string]reflect.Type {
	return map[string]reflect.Type{
		"SpanLifecycleRepo":   reflect.TypeOf((*SpanLifecycleRepo)(nil)).Elem(),
		"ExpiredRowsRepo":     reflect.TypeOf((*ExpiredRowsRepo)(nil)).Elem(),
		"SignalRetentionRepo": reflect.TypeOf((*SignalRetentionRepo)(nil)).Elem(),
		"RollupTierRepo":      reflect.TypeOf((*RollupTierRepo)(nil)).Elem(),
		"ProjectCapRepo":      reflect.TypeOf((*ProjectCapRepo)(nil)).Elem(),
	}
}

// The phases partition Repository: each method sits in exactly one phase and
// together they hold the 29 methods the single interface held.
func TestRepositoryPhasesPartitionTheInterface(t *testing.T) {
	const wantMethods = 29
	full := reflect.TypeOf((*Repository)(nil)).Elem()

	owner := map[string]string{}
	for name, p := range phaseTypes() {
		for i := 0; i < p.NumMethod(); i++ {
			m := p.Method(i).Name
			if prev, dup := owner[m]; dup {
				t.Errorf("method %s is in both %s and %s", m, prev, name)
			}
			owner[m] = name
		}
	}
	if full.NumMethod() != wantMethods || len(owner) != wantMethods {
		t.Errorf("Repository has %d methods and the phases %d, want %d each", full.NumMethod(), len(owner), wantMethods)
	}
	for i := 0; i < full.NumMethod(); i++ {
		if _, ok := owner[full.Method(i).Name]; !ok {
			t.Errorf("method %s of Repository is in no phase", full.Method(i).Name)
		}
	}
}

// bind gives every phase, and the full repo field, the one repository passed in.
func TestBindFillsEveryPhaseFromOneRepo(t *testing.T) {
	repo := &repository.Repository{}
	w := &RetentionWorker{}
	w.bind(repo)

	want := reflect.ValueOf(repo).Pointer()
	if reflect.ValueOf(w.repo).Pointer() != want {
		t.Error("w.repo is not the repository passed in")
	}
	v := reflect.ValueOf(w.phases)
	if v.NumField() != len(phaseTypes()) {
		t.Errorf("repoPhases has %d fields, want one per phase (%d)", v.NumField(), len(phaseTypes()))
	}
	for name, p := range phaseTypes() {
		found := false
		for i := 0; i < v.NumField(); i++ {
			f := v.Field(i)
			if f.Type() != p {
				continue
			}
			found = true
			if f.IsNil() || f.Elem().Pointer() != want {
				t.Errorf("phase %s is not the repository passed in", name)
			}
		}
		if !found {
			t.Errorf("repoPhases has no field of type %s", name)
		}
	}
}
