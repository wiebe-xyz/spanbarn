package service

import (
	"reflect"
	"sort"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// The repository satisfies the union and every group on its own.
var (
	_ QueryRepository    = (*repository.Repository)(nil)
	_ TraceQueryRepo     = (*repository.Repository)(nil)
	_ ServiceStatsRepo   = (*repository.Repository)(nil)
	_ DashboardQueryRepo = (*repository.Repository)(nil)
	_ RollupQueryRepo    = (*repository.Repository)(nil)
	_ HealthQueryRepo    = (*repository.Repository)(nil)
	_ AttributeQueryRepo = (*repository.Repository)(nil)
	_ PromptQueryRepo    = (*repository.Repository)(nil)
)

func queryRepoGroups() map[string]reflect.Type {
	return map[string]reflect.Type{
		"TraceQueryRepo":     reflect.TypeOf((*TraceQueryRepo)(nil)).Elem(),
		"ServiceStatsRepo":   reflect.TypeOf((*ServiceStatsRepo)(nil)).Elem(),
		"DashboardQueryRepo": reflect.TypeOf((*DashboardQueryRepo)(nil)).Elem(),
		"RollupQueryRepo":    reflect.TypeOf((*RollupQueryRepo)(nil)).Elem(),
		"HealthQueryRepo":    reflect.TypeOf((*HealthQueryRepo)(nil)).Elem(),
		"AttributeQueryRepo": reflect.TypeOf((*AttributeQueryRepo)(nil)).Elem(),
		"PromptQueryRepo":    reflect.TypeOf((*PromptQueryRepo)(nil)).Elem(),
	}
}

// The groups partition QueryRepository: each method sits in exactly one group
// and the groups together hold exactly the 42 methods the single interface held.
func TestQueryRepositoryGroupsPartitionTheInterface(t *testing.T) {
	const wantMethods = 42
	full := reflect.TypeOf((*QueryRepository)(nil)).Elem()

	owner := map[string]string{}
	for name, g := range queryRepoGroups() {
		for i := 0; i < g.NumMethod(); i++ {
			m := g.Method(i).Name
			if prev, dup := owner[m]; dup {
				t.Errorf("method %s is in both %s and %s", m, prev, name)
			}
			owner[m] = name
		}
	}

	var union []string
	for i := 0; i < full.NumMethod(); i++ {
		union = append(union, full.Method(i).Name)
	}
	sort.Strings(union)
	if len(union) != wantMethods || len(owner) != wantMethods {
		t.Errorf("QueryRepository has %d methods and the groups %d, want %d each", len(union), len(owner), wantMethods)
	}
	for _, m := range union {
		if _, ok := owner[m]; !ok {
			t.Errorf("method %s of QueryRepository is in no group", m)
		}
	}
}

// NewQueryService hands the one repository to every area field.
func TestNewQueryServiceFillsEveryAreaFromOneRepo(t *testing.T) {
	repo := &repository.Repository{}
	s := NewQueryService(repo, nil, nil)

	v := reflect.ValueOf(s).Elem()
	for name, g := range queryRepoGroups() {
		found := false
		for i := 0; i < v.NumField(); i++ {
			f := v.Field(i)
			if f.Kind() != reflect.Interface || f.Type() != g {
				continue
			}
			found = true
			if f.IsNil() || f.Elem().Pointer() != reflect.ValueOf(repo).Pointer() {
				t.Errorf("field of type %s is not the repository passed in", name)
			}
		}
		if !found {
			t.Errorf("QueryService has no field of type %s", name)
		}
	}
}
