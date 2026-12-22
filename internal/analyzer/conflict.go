package analyzer

import (
	"bytes"
	"sort"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

// KeyConflict summarizes transaction conflicts involving one state key.
// ConflictPairs counts distinct transaction pairs where at least one side wrote.
type KeyConflict struct {
	Access           storage.StateAccess
	TransactionCount int
	ConflictPairs    uint64
}

type conflictHistory struct {
	lastWriter       int
	readers          int
	lastSeenTx       int
	read             bool
	write            bool
	transactionCount int
	conflictPairs    uint64
}

// CountConflicts counts read-after-write, write-after-read, and write-after-write
// conflicts independently for each state key. Repeated accesses by one
// transaction are deduplicated and do not count as conflicts with itself.
func CountConflicts(transactions []TransactionAccess) []KeyConflict {
	histories := make(map[storage.StateAccess]*conflictHistory)
	var touched []*conflictHistory
	for index, transaction := range transactions {
		touched = touched[:0]
		for _, key := range transaction.Reads {
			history := histories[key]
			if history == nil {
				history = &conflictHistory{lastWriter: -1, lastSeenTx: -1}
				histories[key] = history
			}
			if history.lastSeenTx != index {
				history.lastSeenTx = index
				history.read = false
				history.write = false
				touched = append(touched, history)
			}
			history.read = true
		}
		for _, key := range transaction.Writes {
			history := histories[key]
			if history == nil {
				history = &conflictHistory{lastWriter: -1, lastSeenTx: -1}
				histories[key] = history
			}
			if history.lastSeenTx != index {
				history.lastSeenTx = index
				history.read = false
				history.write = false
				touched = append(touched, history)
			}
			history.write = true
		}

		for _, history := range touched {
			history.transactionCount++
			if history.lastWriter >= 0 {
				history.conflictPairs++
			}

			if history.write {
				history.conflictPairs += uint64(history.readers)
				history.readers = 0
				history.lastWriter = index
			} else if history.read {
				history.readers++
			}
		}
	}

	var conflicts []KeyConflict
	for key, history := range histories {
		if history.conflictPairs == 0 {
			continue
		}
		if conflicts == nil {
			conflicts = make([]KeyConflict, 0, len(histories))
		}
		conflicts = append(conflicts, KeyConflict{
			Access:           key,
			TransactionCount: history.transactionCount,
			ConflictPairs:    history.conflictPairs,
		})
	}
	if conflicts == nil {
		return []KeyConflict{}
	}
	sort.Slice(conflicts, func(i, j int) bool {
		if comparison := bytes.Compare(conflicts[i].Access.Address[:], conflicts[j].Access.Address[:]); comparison != 0 {
			return comparison < 0
		}
		if conflicts[i].Access.Kind != conflicts[j].Access.Kind {
			return conflicts[i].Access.Kind < conflicts[j].Access.Kind
		}
		return bytes.Compare(conflicts[i].Access.Slot[:], conflicts[j].Access.Slot[:]) < 0
	})
	return conflicts
}
