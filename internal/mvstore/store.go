package mvstore

import (
	"encoding/binary"
	"errors"
	"math/bits"
	"sort"
	"sync"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

var ErrInvalidTransactionIndex = errors.New("transaction index must be non-negative")

type Version struct {
	TxIndex     int
	Incarnation uint64
	Value       []byte
	Deleted     bool
	Estimate    bool
}

type versionID struct {
	key         storage.StateAccess
	txIndex     int
	incarnation uint64
}

const storeShardCount = 16

type storeShard struct {
	mu       sync.RWMutex
	versions map[storage.StateAccess][]Version
	waiters  map[versionID]chan struct{}
}

type Store struct {
	shards [storeShardCount]storeShard
}

func NewStore() *Store {
	return &Store{}
}

func (s *Store) shardFor(key storage.StateAccess) *storeShard {
	hash := uint64(key.Kind)
	hash ^= binary.LittleEndian.Uint64(key.Address[:8])
	hash = bits.RotateLeft64(hash, 13) ^ binary.LittleEndian.Uint64(key.Address[8:16])
	hash = bits.RotateLeft64(hash, 17) ^ uint64(binary.LittleEndian.Uint32(key.Address[16:20]))
	for offset := 0; offset < len(key.Slot); offset += 8 {
		hash = bits.RotateLeft64(hash, 11) ^ binary.LittleEndian.Uint64(key.Slot[offset:offset+8])
	}
	hash ^= hash >> 30
	hash *= 0xbf58476d1ce4e5b9
	hash ^= hash >> 27
	hash *= 0x94d049bb133111eb
	hash ^= hash >> 31
	return &s.shards[hash&(storeShardCount-1)]
}

func (s *Store) Write(key storage.StateAccess, txIndex int, incarnation uint64, value []byte) error {
	return s.write(key, Version{
		TxIndex:     txIndex,
		Incarnation: incarnation,
		Value:       cloneBytes(value),
	})
}

func (s *Store) Delete(key storage.StateAccess, txIndex int, incarnation uint64) error {
	return s.write(key, Version{
		TxIndex:     txIndex,
		Incarnation: incarnation,
		Deleted:     true,
	})
}

// MarkEstimate announces that a transaction may write this key. Readers from
// later transactions wait until the estimate is replaced by a value or removed.
func (s *Store) MarkEstimate(key storage.StateAccess, txIndex int, incarnation uint64) error {
	if txIndex < 0 {
		return ErrInvalidTransactionIndex
	}

	shard := s.shardFor(key)
	shard.mu.Lock()
	defer shard.mu.Unlock()

	version := Version{TxIndex: txIndex, Incarnation: incarnation, Estimate: true}
	if shard.versions == nil {
		shard.versions = make(map[storage.StateAccess][]Version)
	}
	versions := shard.versions[key]
	index := versionIndex(versions, version)
	if index < len(versions) && sameVersionID(versions[index], version) {
		if !versions[index].Estimate {
			return nil
		}
	} else {
		versions = append(versions, Version{})
		copy(versions[index+1:], versions[index:])
		versions[index] = version
		shard.versions[key] = versions
	}
	id := versionID{key: key, txIndex: txIndex, incarnation: incarnation}
	if shard.waiters == nil {
		shard.waiters = make(map[versionID]chan struct{})
	}
	if shard.waiters[id] == nil {
		shard.waiters[id] = make(chan struct{})
	}
	return nil
}

func (s *Store) write(key storage.StateAccess, version Version) error {
	if version.TxIndex < 0 {
		return ErrInvalidTransactionIndex
	}

	shard := s.shardFor(key)
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if shard.versions == nil {
		shard.versions = make(map[storage.StateAccess][]Version)
	}
	versions := shard.versions[key]
	index := versionIndex(versions, version)
	if index < len(versions) && sameVersionID(versions[index], version) {
		versions[index] = version
		shard.versions[key] = versions
		resolveEstimateLocked(shard, versionID{key: key, txIndex: version.TxIndex, incarnation: version.Incarnation})
		return nil
	}

	versions = append(versions, Version{})
	copy(versions[index+1:], versions[index:])
	versions[index] = version
	shard.versions[key] = versions
	return nil
}

func versionIndex(versions []Version, version Version) int {
	return sort.Search(len(versions), func(i int) bool {
		if versions[i].TxIndex != version.TxIndex {
			return versions[i].TxIndex >= version.TxIndex
		}
		return versions[i].Incarnation >= version.Incarnation
	})
}

// Read returns the newest version written by a lower transaction index. The
// current transaction's private writes are intentionally handled separately.
func (s *Store) Read(key storage.StateAccess, txIndex int) (Version, bool) {
	if txIndex < 0 {
		return Version{}, false
	}

	shard := s.shardFor(key)
	for {
		shard.mu.RLock()
		versions := shard.versions[key]
		var visible Version
		found := false
		for i := len(versions) - 1; i >= 0; i-- {
			if versions[i].TxIndex < txIndex {
				visible = versions[i]
				found = true
				break
			}
		}
		if !found {
			shard.mu.RUnlock()
			return Version{}, false
		}
		if !visible.Estimate {
			visible.Value = cloneBytes(visible.Value)
			shard.mu.RUnlock()
			return visible, true
		}
		wait := shard.waiters[versionID{key: key, txIndex: visible.TxIndex, incarnation: visible.Incarnation}]
		shard.mu.RUnlock()
		if wait != nil {
			<-wait
		}
	}
}

// RemoveEstimate removes an estimate when its transaction did not commit a write
// for that key. Waiting readers are awakened and can fall back to an older version.
func (s *Store) RemoveEstimate(key storage.StateAccess, txIndex int, incarnation uint64) bool {
	shard := s.shardFor(key)
	shard.mu.Lock()
	defer shard.mu.Unlock()

	versions := shard.versions[key]
	target := Version{TxIndex: txIndex, Incarnation: incarnation}
	index := versionIndex(versions, target)
	if index >= len(versions) || !sameVersionID(versions[index], target) || !versions[index].Estimate {
		return false
	}
	copy(versions[index:], versions[index+1:])
	versions = versions[:len(versions)-1]
	if len(versions) == 0 {
		delete(shard.versions, key)
	} else {
		shard.versions[key] = versions
	}
	resolveEstimateLocked(shard, versionID{key: key, txIndex: txIndex, incarnation: incarnation})
	return true
}

func resolveEstimateLocked(shard *storeShard, id versionID) {
	if waiter := shard.waiters[id]; waiter != nil {
		delete(shard.waiters, id)
		close(waiter)
	}
}

// RemoveTransactionVersions removes all speculative writes for a transaction.
// It is used before re-executing that transaction with a newer incarnation, so
// writes made only by an obsolete attempt cannot remain visible to later ones.
func (s *Store) RemoveTransactionVersions(txIndex int) {
	for index := range s.shards {
		s.shards[index].mu.Lock()
	}
	defer func() {
		for index := len(s.shards) - 1; index >= 0; index-- {
			s.shards[index].mu.Unlock()
		}
	}()

	for index := range s.shards {
		shard := &s.shards[index]
		for key, versions := range shard.versions {
			kept := versions[:0]
			for _, version := range versions {
				if version.TxIndex != txIndex {
					kept = append(kept, version)
					continue
				}
				if version.Estimate {
					resolveEstimateLocked(shard, versionID{
						key:         key,
						txIndex:     version.TxIndex,
						incarnation: version.Incarnation,
					})
				}
			}
			if len(kept) == 0 {
				delete(shard.versions, key)
			} else {
				shard.versions[key] = kept
			}
		}
	}
}

func (s *Store) Versions(key storage.StateAccess) []Version {
	shard := s.shardFor(key)
	shard.mu.RLock()
	defer shard.mu.RUnlock()

	stored := shard.versions[key]
	result := make([]Version, len(stored))
	for i, version := range stored {
		version.Value = cloneBytes(version.Value)
		result[i] = version
	}
	return result
}

func sameVersionID(left, right Version) bool {
	return left.TxIndex == right.TxIndex && left.Incarnation == right.Incarnation
}

func cloneBytes(value []byte) []byte {
	return append([]byte(nil), value...)
}
