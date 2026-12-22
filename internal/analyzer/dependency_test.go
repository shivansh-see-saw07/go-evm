package analyzer

import (
	"reflect"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestAnalyzeIndependentTransactions(t *testing.T) {
	key1 := storage.StateAccess{Address: storage.Address{19: 1}, Kind: storage.StorageAccess, Slot: storage.Word{31: 1}}
	key2 := storage.StateAccess{Address: storage.Address{19: 1}, Kind: storage.StorageAccess, Slot: storage.Word{31: 2}}
	key3 := storage.StateAccess{Address: storage.Address{19: 2}, Kind: storage.StorageAccess, Slot: storage.Word{31: 1}}

	analysis := Analyze([]TransactionAccess{
		{Writes: []storage.StateAccess{key1}, Work: 2},
		{Writes: []storage.StateAccess{key2}, Work: 3},
		{Writes: []storage.StateAccess{key3}, Work: 5},
	})
	if !reflect.DeepEqual(analysis.Edges, [][]int{{}, {}, {}}) {
		t.Fatalf("edges = %v, want no dependencies", analysis.Edges)
	}
	if analysis.TotalWork != 10 || analysis.CriticalPath != 5 {
		t.Fatalf("work/path = %d/%d, want 10/5", analysis.TotalWork, analysis.CriticalPath)
	}
	if analysis.TheoreticalMaxSpeedup != 2 {
		t.Fatalf("speedup = %f, want 2", analysis.TheoreticalMaxSpeedup)
	}
}

func TestAnalyzeBuildsReadWriteDependencies(t *testing.T) {
	keyA := storage.StateAccess{Address: storage.Address{19: 1}, Kind: storage.StorageAccess, Slot: storage.Word{31: 1}}
	keyB := storage.StateAccess{Address: storage.Address{19: 1}, Kind: storage.StorageAccess, Slot: storage.Word{31: 2}}
	transactions := []TransactionAccess{
		{Writes: []storage.StateAccess{keyA}, Work: 2},
		{Reads: []storage.StateAccess{keyA}, Writes: []storage.StateAccess{keyB}, Work: 3},
		{Reads: []storage.StateAccess{keyB}, Writes: []storage.StateAccess{keyA}, Work: 5},
	}

	analysis := Analyze(transactions)
	wantEdges := [][]int{{1, 2}, {2}, {}}
	if !reflect.DeepEqual(analysis.Edges, wantEdges) {
		t.Fatalf("edges = %v, want %v", analysis.Edges, wantEdges)
	}
	if analysis.TotalWork != 10 || analysis.CriticalPath != 10 {
		t.Fatalf("work/path = %d/%d, want 10/10", analysis.TotalWork, analysis.CriticalPath)
	}
	if analysis.TheoreticalMaxSpeedup != 1 {
		t.Fatalf("speedup = %f, want 1", analysis.TheoreticalMaxSpeedup)
	}
}

func TestAnalyzeDeduplicatesRepeatedAccessesAndHandlesEmptyInput(t *testing.T) {
	key := storage.StateAccess{Address: storage.Address{19: 1}, Kind: storage.BalanceAccess}
	analysis := Analyze([]TransactionAccess{
		{Reads: []storage.StateAccess{key, key}, Writes: []storage.StateAccess{key, key}},
		{Reads: []storage.StateAccess{key}},
	})
	if !reflect.DeepEqual(analysis.Edges, [][]int{{1}, {}}) {
		t.Fatalf("edges = %v, want [[1] []]", analysis.Edges)
	}

	empty := Analyze(nil)
	if len(empty.Edges) != 0 || empty.TotalWork != 0 || empty.CriticalPath != 0 || empty.TheoreticalMaxSpeedup != 0 {
		t.Fatalf("empty analysis = %+v, want zero values", empty)
	}
}
