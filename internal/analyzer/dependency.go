package analyzer

import (
	"sort"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type TransactionAccess struct {
	Reads  []storage.StateAccess
	Writes []storage.StateAccess
	Work   uint64
}

type Analysis struct {
	Edges                 [][]int
	TotalWork             uint64
	CriticalPath          uint64
	TheoreticalMaxSpeedup float64
}

type keyHistory struct {
	lastWriter int
	readers    map[int]struct{}
}

func Analyze(transactions []TransactionAccess) Analysis {
	count := len(transactions)
	outgoing := make([]map[int]struct{}, count)
	predecessors := make([]map[int]struct{}, count)
	histories := make(map[storage.StateAccess]*keyHistory)

	getHistory := func(key storage.StateAccess) *keyHistory {
		history := histories[key]
		if history == nil {
			history = &keyHistory{lastWriter: -1, readers: make(map[int]struct{})}
			histories[key] = history
		}
		return history
	}
	addEdge := func(from, to int) {
		if from < 0 || from == to {
			return
		}
		if outgoing[from] == nil {
			outgoing[from] = make(map[int]struct{})
		}
		if _, exists := outgoing[from][to]; exists {
			return
		}
		outgoing[from][to] = struct{}{}
		if predecessors[to] == nil {
			predecessors[to] = make(map[int]struct{})
		}
		predecessors[to][from] = struct{}{}
	}

	for index, transaction := range transactions {
		seenReads := make(map[storage.StateAccess]struct{}, len(transaction.Reads))
		for _, key := range transaction.Reads {
			if _, duplicate := seenReads[key]; duplicate {
				continue
			}
			seenReads[key] = struct{}{}
			history := getHistory(key)
			addEdge(history.lastWriter, index)
			history.readers[index] = struct{}{}
		}

		seenWrites := make(map[storage.StateAccess]struct{}, len(transaction.Writes))
		for _, key := range transaction.Writes {
			if _, duplicate := seenWrites[key]; duplicate {
				continue
			}
			seenWrites[key] = struct{}{}
			history := getHistory(key)
			addEdge(history.lastWriter, index)
			for reader := range history.readers {
				addEdge(reader, index)
			}
			history.readers = make(map[int]struct{})
			history.lastWriter = index
		}
	}

	analysis := Analysis{Edges: make([][]int, count)}
	criticalPathEnds := make([]uint64, count)
	for index, transaction := range transactions {
		work := transaction.Work
		if work == 0 {
			work = 1
		}
		analysis.TotalWork = saturatedAdd(analysis.TotalWork, work)

		var longestPredecessor uint64
		for predecessor := range predecessors[index] {
			if criticalPathEnds[predecessor] > longestPredecessor {
				longestPredecessor = criticalPathEnds[predecessor]
			}
		}
		criticalPathEnds[index] = saturatedAdd(longestPredecessor, work)
		if criticalPathEnds[index] > analysis.CriticalPath {
			analysis.CriticalPath = criticalPathEnds[index]
		}

		analysis.Edges[index] = make([]int, 0, len(outgoing[index]))
		for target := range outgoing[index] {
			analysis.Edges[index] = append(analysis.Edges[index], target)
		}
		sort.Ints(analysis.Edges[index])
	}

	if analysis.CriticalPath > 0 {
		analysis.TheoreticalMaxSpeedup = float64(analysis.TotalWork) / float64(analysis.CriticalPath)
	}
	return analysis
}

func saturatedAdd(left, right uint64) uint64 {
	if ^uint64(0)-left < right {
		return ^uint64(0)
	}
	return left + right
}
