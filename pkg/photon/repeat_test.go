package photon

import (
	"encoding/binary"
	"slices"
	"sync"
	"testing"
)

// numbered gives a packet with one command its place in a connection.
func numbered(packet []byte, challenge uint32, channel byte, sequence uint32) []byte {
	packet = slices.Clone(packet)
	binary.BigEndian.PutUint32(packet[8:], challenge)
	packet[PhotonHeaderLength+1] = channel
	binary.BigEndian.PutUint32(packet[PhotonHeaderLength+8:], sequence)
	return packet
}

func TestRepeatedCommandIsDeliveredOnce(t *testing.T) {
	silver := buildStringEventPacket(62, "silver")
	first := numbered(silver, 7, 1, 100)
	late := slices.Clone(first)
	late[7]++ // it is sent again at another time
	unreliable := buildCommandPacket(CommandTypeSendUnreliable, []byte{0, 0, 0, 1}, []byte{0xF3, MessageTypeEventData, 62, 0})
	for name, tc := range map[string]struct {
		second []byte
		events int
	}{
		"again":              {late, 1},
		"next number":        {numbered(silver, 7, 1, 101), 2},
		"other channel":      {numbered(silver, 7, 2, 100), 2},
		"other connection":   {numbered(silver, 8, 1, 100), 2},
		"numbers start over": {numbered(buildStringEventPacket(62, "gold"), 7, 1, 100), 2},
	} {
		t.Run(name, func(t *testing.T) {
			handler := &decodeHandler{}
			parser := NewParser(handler)
			defer parser.Close()
			for _, packet := range [][]byte{first, tc.second} {
				if err := parser.ParsePacket(packet); err != nil {
					t.Fatal(err)
				}
			}
			if handler.events != tc.events {
				t.Errorf("events = %d, want %d", handler.events, tc.events)
			}
			if got := parser.Stats.GetCommandsRepeated(); got != uint64(2-tc.events) {
				t.Errorf("repeated = %d, want %d", got, 2-tc.events)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 0 {
				t.Errorf("malformed = %d, want 0", got)
			}
		})
	}

	// These are never sent again, and their number is of the last reliable one.
	for name, packet := range map[string][]byte{"without a number": silver, "unreliable": numbered(unreliable, 7, 1, 100)} {
		handler := &decodeHandler{}
		parser := NewParser(handler)
		_ = parser.ParsePacket(packet)
		_ = parser.ParsePacket(packet)
		parser.Close()
		if handler.events != 2 {
			t.Errorf("%s: events = %d, want 2", name, handler.events)
		}
	}
}

// A repeated command must not hide the ones after it in the packet.
func TestRepeatedCommandKeepsTheRestOfThePacket(t *testing.T) {
	first := numbered(buildStringEventPacket(62, "silver"), 7, 1, 100)
	second := numbered(buildStringEventPacket(62, "gold"), 7, 1, 101)
	both := append(slices.Clone(first), second[PhotonHeaderLength:]...)
	both[3] = 2 // commands
	handler := &decodeHandler{}
	parser := NewParser(handler)
	defer parser.Close()
	_ = parser.ParsePacket(first)
	_ = parser.ParsePacket(both)
	if handler.events != 2 {
		t.Errorf("events = %d, want 2", handler.events)
	}
}

func TestRepeatedFragments(t *testing.T) {
	body := buildStringEventPacket(62, "silver")[PhotonHeaderLength+CommandHeaderLength:]
	a := numbered(buildFragmentPacketWithSeq(body[:4], uint32(len(body)), 0, 100), 7, 1, 100)
	b := numbered(buildFragmentPacketWithSeq(body[4:], uint32(len(body)), 4, 100), 7, 1, 101)
	handler := &decodeHandler{}
	parser := NewParser(handler)
	defer parser.Close()
	for _, packet := range [][]byte{a, a, b, a, b} {
		_ = parser.ParsePacket(packet)
	}
	if handler.events != 1 || parser.PendingFragmentsCount() != 0 {
		t.Errorf("events = %d and %d pending, want 1 and none", handler.events, parser.PendingFragmentsCount())
	}
	if got := parser.Stats.GetCommandsRepeated(); got != 3 {
		t.Errorf("repeated = %d, want 3", got)
	}
}

func TestRecentCommandsForgetTheOldest(t *testing.T) {
	c := newRecentCommands()
	seen := func(n int32) bool { return c.repeated(7, 1, CommandTypeSendReliable, n, nil) }
	for n := range int32(maxRecentCommands) {
		if seen(n + 1) {
			t.Fatalf("command %d is new", n+1)
		}
	}
	if !seen(1) || !seen(maxRecentCommands) {
		t.Error("a command was forgotten too early")
	}
	for n := range int32(3) {
		if seen(maxRecentCommands + 1 + n) {
			t.Errorf("command %d is new", maxRecentCommands+1+n)
		}
	}
	if !seen(4) {
		t.Error("command 4 was forgotten before older ones")
	}
	if seen(1) {
		t.Error("the oldest command is still known")
	}
	if len(c.known) != maxRecentCommands {
		t.Errorf("%d commands are kept, want %d", len(c.known), maxRecentCommands)
	}
}

// Two capture devices can see the same packet. Needs the race detector.
func TestRepeatedCommandFromTwoDevices(t *testing.T) {
	handler := &concurrentHandler{expected: map[byte]string{62: "silver"}}
	parser := NewParser(handler)
	defer parser.Close()
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for n := range uint32(500) {
				_ = parser.ParsePacket(numbered(buildStringEventPacket(62, "silver"), 7, 1, n+1))
			}
		})
	}
	wg.Wait()
	if got := handler.delivered.Load(); got != 500 {
		t.Errorf("delivered = %d, want 500", got)
	}
}
