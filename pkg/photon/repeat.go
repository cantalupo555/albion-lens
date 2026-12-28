package photon

import (
	"encoding/binary"
	"hash/maphash"
	"sync"
)

// maxRecentCommands is how many reliable commands are remembered. One is sent
// again within seconds, and a crowded map has some hundreds of them per second.
const maxRecentCommands = 8192

// recentCommands tells whether a reliable command was already seen. The sender
// repeats one, with the same number, when it does not know that it arrived. It
// has the number and the content, so that a connection that starts its numbers
// again loses nothing. The zero value is not ready: use newRecentCommands.
type recentCommands struct {
	mu    sync.Mutex
	seed  maphash.Seed
	known map[uint64]struct{}
	order [maxRecentCommands]uint64 // a ring with the same keys, to drop the oldest
	next  int
}

func newRecentCommands() *recentCommands {
	return &recentCommands{seed: maphash.MakeSeed(), known: make(map[uint64]struct{}, maxRecentCommands)}
}

// repeated reports whether the command came before, and remembers it. challenge
// identifies the connection, and each channel counts by itself.
func (c *recentCommands) repeated(challenge uint32, channel, commandType byte, sequence int32, data []byte) bool {
	if sequence == 0 { // reliable commands start at 1
		return false
	}
	var head [10]byte
	binary.BigEndian.PutUint32(head[0:], challenge)
	binary.BigEndian.PutUint32(head[4:], uint32(sequence))
	head[8], head[9] = channel, commandType
	var h maphash.Hash
	h.SetSeed(c.seed)
	_, _ = h.Write(head[:]) // never fails
	_, _ = h.Write(data)
	key := h.Sum64()

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.known[key]; ok {
		return true
	}
	if len(c.known) == maxRecentCommands {
		delete(c.known, c.order[c.next])
	}
	c.known[key] = struct{}{}
	c.order[c.next] = key
	c.next = (c.next + 1) % maxRecentCommands
	return false
}
