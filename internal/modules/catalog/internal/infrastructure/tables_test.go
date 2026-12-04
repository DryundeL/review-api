package infrastructure

import (
	"sort"
	"testing"

	"review-api/internal/modules/catalog/contract"
)

func TestTablesMatchContractTypes(t *testing.T) {
	t.Parallel()
	want := contract.Types()
	sort.Strings(want)
	got := make([]string, 0, len(tables))
	for code := range tables {
		got = append(got, code)
	}
	sort.Strings(got)
	if len(got) != len(want) {
		t.Fatalf("tables=%v types=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tables=%v types=%v", got, want)
		}
	}
	seen := map[string]bool{}
	for _, code := range want {
		name, ok := Table(code)
		if !ok || name == "" || seen[name] {
			t.Fatalf("code %q: table %q ok=%v", code, name, ok)
		}
		seen[name] = true
	}
	if _, ok := Table("media_objects; DROP TABLE x"); ok {
		t.Fatal("unknown code resolved")
	}
}
