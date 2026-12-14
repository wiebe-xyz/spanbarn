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
	_ ShardRepo           = (*repository.Repository)(nil)
	_ SpaceRepo           = (*repository.Repository)(nil)
)

// phaseOf is the interface type T, for the phase table below.
func phaseOf[T any]() reflect.Type { return reflect.TypeFor[T]() }

func phaseTypes() map[string]reflect.Type {
	return map[string]reflect.Type{
		"SpanLifecycleRepo":   phaseOf[SpanLifecycleRepo](),
		"ExpiredRowsRepo":     phaseOf[ExpiredRowsRepo](),
		"SignalRetentionRepo": phaseOf[SignalRetentionRepo](),
		"RollupTierRepo":      phaseOf[RollupTierRepo](),
		"ProjectCapRepo":      phaseOf[ProjectCapRepo](),
		"ShardRepo":           phaseOf[ShardRepo](),
		"SpaceRepo":           phaseOf[SpaceRepo](),
	}
}

// The phases partition Repository: each method sits in exactly one phase and
// together they hold every method of the single interface. The shard, space and project-log
// methods the worker once probed by type assertion are in ShardRepo, SpaceRepo
// and ProjectCapRepo, so a changed signature fails to compile.
func TestRepositoryPhasesPartitionTheInterface(t *testing.T) {
	const wantMethods = 34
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
