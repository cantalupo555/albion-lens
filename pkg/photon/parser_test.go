package photon

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// mockHandler implements PhotonHandler for testing
type mockHandler struct {
	events          int
	requests        int
	responses       int
	lastEventParams int
}

func (m *mockHandler) OnEvent(eventCode byte, parameters Params) {
	m.events++
	m.lastEventParams = parameters.Len()
}

func (m *mockHandler) OnRequest(operationCode byte, parameters Params) {
	m.requests++
}

func (m *mockHandler) OnResponse(operationCode byte, returnCode int16, debugMessage string, parameters Params) {
	m.responses++
}

func TestNewParser(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	if parser == nil {
		t.Fatal("NewParser returned nil")
	}

	if parser.pendingFragments == nil {
		t.Error("pendingFragments map not initialized")
	}

	if parser.stopCleanup == nil {
		t.Error("stopCleanup channel not initialized")
	}
}

func TestParserClose(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)

	// Close blocks until cleanupLoop has exited; returning here means the
	// WaitGroup was satisfied — the goroutine called Done().
	parser.Close()
}

func TestPendingFragmentsCount(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	if count := parser.PendingFragmentsCount(); count != 0 {
		t.Errorf("expected 0 pending fragments, got %d", count)
	}

	// Manually add a fragment for testing
	parser.fragmentsMu.Lock()
	parser.pendingFragments[1] = &fragmentedPacket{
		totalLength:  100,
		payload:      make([]byte, 100),
		bytesWritten: 50,
		createdAt:    time.Now(),
	}
	parser.fragmentsMu.Unlock()

	if count := parser.PendingFragmentsCount(); count != 1 {
		t.Errorf("expected 1 pending fragment, got %d", count)
	}
}

func TestCleanupExpiredFragments(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// Add an expired fragment (created 1 minute ago)
	parser.fragmentsMu.Lock()
	parser.pendingFragments[1] = &fragmentedPacket{
		totalLength:  100,
		payload:      make([]byte, 100),
		bytesWritten: 50,
		createdAt:    time.Now().Add(-1 * time.Minute), // 1 minute ago (expired)
	}

	// Add a fresh fragment
	parser.pendingFragments[2] = &fragmentedPacket{
		totalLength:  100,
		payload:      make([]byte, 100),
		bytesWritten: 50,
		createdAt:    time.Now(), // Just created (not expired)
	}
	parser.fragmentsMu.Unlock()

	if count := parser.PendingFragmentsCount(); count != 2 {
		t.Fatalf("expected 2 pending fragments before cleanup, got %d", count)
	}

	// Run cleanup
	parser.cleanupExpiredFragments()

	// The expired entry was inserted directly, bypassing the admission
	// charge, so its release must clamp the counter at zero.
	if got := parser.pendingBytes; got != 0 {
		t.Errorf("pendingBytes = %d, want 0 (clamped release of uncharged entry)", got)
	}

	// Should have removed the expired one
	if count := parser.PendingFragmentsCount(); count != 1 {
		t.Errorf("expected 1 pending fragment after cleanup, got %d", count)
	}

	// Verify the correct one was removed
	parser.fragmentsMu.RLock()
	_, exists1 := parser.pendingFragments[1]
	_, exists2 := parser.pendingFragments[2]
	parser.fragmentsMu.RUnlock()

	if exists1 {
		t.Error("expired fragment (seq 1) should have been removed")
	}

	if !exists2 {
		t.Error("fresh fragment (seq 2) should still exist")
	}
}

func TestCleanupLoopStops(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)

	// Close blocks until cleanupLoop exits — no sleep needed.
	parser.Close()

	// Verify stopCleanup was actually closed (proves Close ran).
	select {
	case <-parser.stopCleanup:
		// expected — channel is closed
	default:
		t.Error("stopCleanup not closed after Close()")
	}
}

func TestParserDoubleCloseNoPanic(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)

	parser.Close()
	// Second close must not panic (sync.Once guards it).
	parser.Close()
}

func TestParserCloseBlocksUntilGoroutineExits(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)

	// Before Close, stopCleanup must be open.
	select {
	case <-parser.stopCleanup:
		t.Fatal("stopCleanup closed before Close()")
	default:
	}

	// Close blocks until cleanupLoop has called wg.Done().
	parser.Close()

	// After Close, stopCleanup is closed.
	select {
	case <-parser.stopCleanup:
		// expected
	default:
		t.Error("stopCleanup not closed after Close()")
	}

	// wg.Wait() should return immediately — goroutine already exited.
	parser.wg.Wait()
}

func TestFragmentTTLConstants(t *testing.T) {
	// Verify constants are set correctly
	if FragmentTTL != 30*time.Second {
		t.Errorf("expected FragmentTTL to be 30s, got %v", FragmentTTL)
	}

	if FragmentCleanupInterval != 10*time.Second {
		t.Errorf("expected FragmentCleanupInterval to be 10s, got %v", FragmentCleanupInterval)
	}
}

// photonHeader builds a 12-byte Photon header for tests.
// Layout: peerId[0:2] | flags | commandCount | timestamp[4] | challenge[4]
func photonHeader(flags byte, commandCount byte) []byte {
	h := make([]byte, PhotonHeaderLength)
	h[2] = flags
	h[3] = commandCount
	return h
}

// commandHeader builds a 12-byte Photon command header for tests.
// commandLength is the total length INCLUDING the 12-byte header itself,
// matching the parser's interpretation (dataLength = commandLength - CommandHeaderLength).
func commandHeader(commandType byte, commandLength uint32) []byte {
	h := make([]byte, CommandHeaderLength)
	h[0] = commandType
	h[4] = byte(commandLength >> 24)
	h[5] = byte(commandLength >> 16)
	h[6] = byte(commandLength >> 8)
	h[7] = byte(commandLength)
	return h
}

// TestParsePacket_CommandHeaderTruncated verifies that a packet with a valid
// Photon header but no command bytes (commandCount > 0 but buffer empty) is
// counted as malformed, not processed.
func TestParsePacket_CommandHeaderTruncated(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// 12-byte header claims 1 command, but no command bytes follow.
	payload := photonHeader(0, 1)

	if err := parser.ParsePacket(payload); err != nil {
		t.Fatalf("ParsePacket returned error: %v", err)
	}

	if got := parser.Stats.GetPacketsMalformed(); got != 1 {
		t.Errorf("PacketsMalformed = %d, want 1", got)
	}
	if got := parser.Stats.GetPacketsProcessed(); got != 0 {
		t.Errorf("PacketsProcessed = %d, want 0", got)
	}
}

// TestParsePacket_CommandDataTruncated verifies that a packet whose command
// header advertises more data bytes than actually present is counted as
// malformed.
func TestParsePacket_CommandDataTruncated(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// Header (commandCount=1) + command header claiming commandLength=100
	// (dataLength=88) but no data bytes follow.
	payload := append(photonHeader(0, 1), commandHeader(0, 100)...)

	if err := parser.ParsePacket(payload); err != nil {
		t.Fatalf("ParsePacket returned error: %v", err)
	}

	if got := parser.Stats.GetPacketsMalformed(); got != 1 {
		t.Errorf("PacketsMalformed = %d, want 1", got)
	}
	if got := parser.Stats.GetPacketsProcessed(); got != 0 {
		t.Errorf("PacketsProcessed = %d, want 0", got)
	}
}

// TestParsePacket_NoCommands_Processed verifies that a packet with commandCount=0
// (ack-only) is counted as processed, not malformed.
func TestParsePacket_NoCommands_Processed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	payload := photonHeader(0, 0)

	if err := parser.ParsePacket(payload); err != nil {
		t.Fatalf("ParsePacket returned error: %v", err)
	}

	if got := parser.Stats.GetPacketsProcessed(); got != 1 {
		t.Errorf("PacketsProcessed = %d, want 1", got)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 0 {
		t.Errorf("PacketsMalformed = %d, want 0", got)
	}
}

// TestParsePacket_ValidUnknownCommand_Processed verifies that a well-formed
// packet with an unknown command type (hits the default branch) is counted
// as processed. commandLength=12 means dataLength=0, so no payload bytes
// are expected.
func TestParsePacket_ValidUnknownCommand_Processed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// Header (commandCount=1) + command header with commandType=99 (unknown,
	// hits default branch) and commandLength=12 (dataLength=0).
	payload := append(photonHeader(0, 1), commandHeader(99, uint32(CommandHeaderLength))...)

	if err := parser.ParsePacket(payload); err != nil {
		t.Fatalf("ParsePacket returned error: %v", err)
	}

	if got := parser.Stats.GetPacketsProcessed(); got != 1 {
		t.Errorf("PacketsProcessed = %d, want 1", got)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 0 {
		t.Errorf("PacketsMalformed = %d, want 0", got)
	}
}

// TestParsePacket_Disconnect_Processed verifies that a well-formed packet
// carrying a Disconnect command is counted as processed. This guards the
// IncrPacketsProcessed() call before the early return in the Disconnect
// case: if that call is accidentally removed, the processed
// counter would silently under-count disconnect packets.
func TestParsePacket_Disconnect_Processed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// Header (commandCount=1) + command header with commandType=Disconnect
	// and commandLength=12 (dataLength=0).
	payload := append(photonHeader(0, 1), commandHeader(CommandTypeDisconnect, uint32(CommandHeaderLength))...)

	if err := parser.ParsePacket(payload); err != nil {
		t.Fatalf("ParsePacket returned error: %v", err)
	}

	if got := parser.Stats.GetPacketsProcessed(); got != 1 {
		t.Errorf("PacketsProcessed = %d, want 1 (Disconnect must be counted as processed)", got)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 0 {
		t.Errorf("PacketsMalformed = %d, want 0", got)
	}
}

// appendVarint appends a protobuf-style varint to dst.
func appendVarint(dst []byte, v uint32) []byte {
	for v >= 0x80 {
		dst = append(dst, byte(v)|0x80)
		v >>= 7
	}
	return append(dst, byte(v))
}

// reliableEventPayload builds a reliable message body with n zero-valued
// parameters. Parameter IDs are byte(i); for n > 256 the IDs wrap, which is
// safe when a test only asserts the table length.
func reliableEventPayload(n int, signature, messageType, eventCode byte) []byte {
	payload := []byte{signature, messageType, eventCode}
	payload = appendVarint(payload, uint32(n))
	for i := 0; i < n; i++ {
		payload = append(payload, byte(i), P18IntZero)
	}
	return payload
}

// buildCommandPacket wraps a command payload in the Photon session and command
// headers. prefix is inserted between the command header and the reliable
// body (used for the 4-byte unreliable sequence number).
func buildCommandPacket(commandType byte, prefix, body []byte) []byte {
	data := append(append([]byte{}, prefix...), body...)
	packet := append(photonHeader(0, 1), commandHeader(commandType, uint32(CommandHeaderLength+len(data)))...)
	return append(packet, data...)
}

// TestParsePacket_VarintParameterCount guards the Protocol18 varint parameter
// count. The old single-byte read parses 128 parameters as 126 and 200 as a
// shifted, shorter table.
func TestParsePacket_VarintParameterCount(t *testing.T) {
	for _, n := range []int{127, 128, 200, 300} {
		t.Run(fmt.Sprintf("%d_params", n), func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			body := reliableEventPayload(n, 0xF3, MessageTypeEventData, 1)
			packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if handler.events != 1 {
				t.Fatalf("events = %d, want 1", handler.events)
			}
			if handler.lastEventParams != n {
				t.Fatalf("parameters = %d, want %d", handler.lastEventParams, n)
			}
			if got := parser.Stats.GetPacketsProcessed(); got != 1 {
				t.Fatalf("PacketsProcessed = %d, want 1", got)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 0 {
				t.Fatalf("PacketsMalformed = %d, want 0", got)
			}
		})
	}
}

// TestParsePacket_UnreliablePrefix verifies that the 4-byte unreliable
// sequence is skipped exactly: a non-zero prefix must not be decoded as the
// reliable signature.
func TestParsePacket_UnreliablePrefix(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 7)
	packet := buildCommandPacket(CommandTypeSendUnreliable, []byte{0xAA, 0xBB, 0xCC, 0xDD}, body)

	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.events != 1 || handler.lastEventParams != 1 {
		t.Fatalf("events=%d params=%d, want 1/1 after the unreliable prefix", handler.events, handler.lastEventParams)
	}
}

// TestParsePacket_InvalidSignature verifies that a non-0xF3 reliable signature
// is rejected on both the reliable and unreliable command paths.
func TestParsePacket_InvalidSignature(t *testing.T) {
	cases := []struct {
		name        string
		commandType byte
		prefix      []byte
		signature   byte
	}{
		{name: "reliable", commandType: CommandTypeSendReliable, signature: 0x00},
		{name: "reliable_above", commandType: CommandTypeSendReliable, signature: 0xFF},
		{name: "unreliable", commandType: CommandTypeSendUnreliable, prefix: make([]byte, 4), signature: 0x00},
		{name: "unreliable_above", commandType: CommandTypeSendUnreliable, prefix: make([]byte, 4), signature: 0xFF},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			body := reliableEventPayload(1, tc.signature, MessageTypeEventData, 1)
			packet := buildCommandPacket(tc.commandType, tc.prefix, body)

			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if handler.events != 0 || handler.requests != 0 || handler.responses != 0 {
				t.Fatalf("handler called for invalid signature: events=%d requests=%d responses=%d",
					handler.events, handler.requests, handler.responses)
			}
			if got := parser.Stats.GetMessagesSignatureRejected(); got != 1 {
				t.Fatalf("MessagesSignatureRejected = %d, want 1", got)
			}
		})
	}

	// A valid signature must not count as rejected.
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()
	if err := parser.ParsePacket(buildCommandPacket(CommandTypeSendReliable, nil, reliableEventPayload(1, 0xF3, MessageTypeEventData, 1))); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.events != 1 {
		t.Fatalf("events = %d, want 1 for valid signature", handler.events)
	}
	if got := parser.Stats.GetMessagesSignatureRejected(); got != 0 {
		t.Fatalf("MessagesSignatureRejected = %d, want 0 for valid signature", got)
	}
}

// TestParsePacket_SkipsInternalRequestType6 verifies that type 6 is not
// decoded as an operation request, and that the skip does not widen to a
// handled type. The switch has no type-6 case, so the early return documents
// intent and the default branch would also return processed; the type-2
// companion is what catches an over-broad skip.
func TestParsePacket_SkipsInternalRequestType6(t *testing.T) {
	cases := []struct {
		name         string
		messageType  byte
		wantRequests int
	}{
		{name: "type6_skipped", messageType: MessageTypeInternalRequest, wantRequests: 0},
		{name: "type2_decoded", messageType: MessageTypeOperationRequest, wantRequests: 1},
		{name: "unknown_skipped", messageType: 5, wantRequests: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			// Operation code 0x01 plus a valid empty parameter table.
			body := []byte{0xF3, tc.messageType, 0x01, 0x00}
			packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if handler.requests != tc.wantRequests {
				t.Fatalf("requests = %d, want %d", handler.requests, tc.wantRequests)
			}
			if got := parser.Stats.GetRequestsDecoded(); got != uint64(tc.wantRequests) {
				t.Fatalf("RequestsDecoded = %d, want %d", got, tc.wantRequests)
			}
			if got := parser.Stats.GetPacketsProcessed(); got != 1 {
				t.Fatalf("PacketsProcessed = %d, want 1", got)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 0 {
				t.Fatalf("PacketsMalformed = %d, want 0", got)
			}
		})
	}
}

// TestParsePacket_KeepsType7Response verifies that types 3 and 7 still reach
// OnResponse after the type 6 skip is added, and count as processed.
func TestParsePacket_KeepsType7Response(t *testing.T) {
	cases := []struct {
		name        string
		messageType byte
	}{
		{name: "type7_internal", messageType: MessageTypeInternalResponse},
		{name: "type3_operation", messageType: MessageTypeOperationResponse},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			// signature, response type, operation code 2, return code 0, debug type 0, zero params
			body := []byte{0xF3, tc.messageType, 0x02, 0x00, 0x00, 0x00, 0x00}
			packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if handler.responses != 1 {
				t.Fatalf("responses = %d, want 1 (response must still be decoded)", handler.responses)
			}
			if got := parser.Stats.GetPacketsProcessed(); got != 1 {
				t.Fatalf("PacketsProcessed = %d, want 1", got)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 0 {
				t.Fatalf("PacketsMalformed = %d, want 0", got)
			}
		})
	}
}

// concurrentHandler is race-free by construction: its only mutable state is
// an atomic error counter and its expected map is read-only.
type concurrentHandler struct {
	expected  map[byte]string
	delivered atomic.Int64
	errors    atomic.Int64
}

func (h *concurrentHandler) OnRequest(byte, Params)                 {}
func (h *concurrentHandler) OnResponse(byte, int16, string, Params) {}
func (h *concurrentHandler) OnEvent(code byte, params Params) {
	h.delivered.Add(1)
	want, ok := h.expected[code]
	if !ok || params.Len() != 1 {
		h.errors.Add(1)
		return
	}
	got, ok := params.GetAny(1)
	if !ok {
		h.errors.Add(1)
		return
	}
	s, ok := got.(string)
	if !ok || s != want {
		h.errors.Add(1)
	}
}

func buildStringEventPacket(code byte, value string) []byte {
	body := []byte{0xF3, MessageTypeEventData, code}
	body = appendVarint(body, 1)
	body = append(body, 1, P18String)
	body = appendVarint(body, uint32(len(value)))
	body = append(body, value...)
	return buildCommandPacket(CommandTypeSendReliable, nil, body)
}

func TestParserConcurrentParsePackets(t *testing.T) {
	const goroutines = 8
	const iterations = 200

	expected := make(map[byte]string, goroutines)
	packets := make([][]byte, goroutines)
	for i := 0; i < goroutines; i++ {
		code := byte(i + 1)
		value := fmt.Sprintf("g%d", i)
		expected[code] = value
		packets[i] = buildStringEventPacket(code, value)
	}

	handler := &concurrentHandler{expected: expected}
	parser := NewParser(handler)
	defer parser.Close()

	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(packet []byte) {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				if err := parser.ParsePacket(packet); err != nil {
					handler.errors.Add(1)
				}
			}
		}(packets[i])
	}
	wg.Wait()

	if got := handler.errors.Load(); got != 0 {
		t.Fatalf("concurrent parse errors = %d, want 0", got)
	}
	if got := handler.delivered.Load(); got != int64(goroutines*iterations) {
		t.Fatalf("delivered events = %d, want %d", got, goroutines*iterations)
	}
}

func TestReleaseParametersDropsOversized(t *testing.T) {
	parser := NewParser(&mockHandler{})
	defer parser.Close()

	// len != cap pins the capacity-based check: a len-based check would keep
	// this buffer even though its capacity exceeds the pool limit.
	buf := make(Parameters, 1, 1025)
	buf[0].Blob = []byte{0x01}
	parser.releaseParameters(&buf)
	if buf != nil {
		t.Fatalf("oversized buffer was not dropped: len=%d cap=%d", len(buf), cap(buf))
	}

	got := parser.paramPool.Get().(*Parameters)
	if cap(*got) > 1024 {
		t.Fatalf("pool returned oversized buffer: cap=%d", cap(*got))
	}
}

func TestParsePacket_MalformedParameterTableCountsMalformed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// Valid signature/event, count=1, key=1, type Float, but no 4-byte value.
	body := []byte{0xF3, MessageTypeEventData, 1, 0x01, 0x01, P18Float}
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.events != 0 {
		t.Fatalf("events = %d, want 0 for a malformed parameter table", handler.events)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 1 {
		t.Fatalf("PacketsMalformed = %d, want 1", got)
	}
	if got := parser.Stats.GetPacketsProcessed(); got != 0 {
		t.Fatalf("PacketsProcessed = %d, want 0", got)
	}
}

func TestParsePacket_CommandLengthTooShort(t *testing.T) {
	// commandLength below the 12-byte command header is malformed, including
	// the boundary just under it where dataLength would go negative.
	for _, commandLength := range []uint32{4, 11} {
		t.Run(fmt.Sprintf("commandLength_%d", commandLength), func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			packet := append(photonHeader(0, 1), commandHeader(CommandTypeSendReliable, commandLength)...)
			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 1 {
				t.Fatalf("PacketsMalformed = %d, want 1", got)
			}
			if got := parser.Stats.GetPacketsProcessed(); got != 0 {
				t.Fatalf("PacketsProcessed = %d, want 0", got)
			}
		})
	}
}

func TestParsePacket_UnreliableLengthTooShort(t *testing.T) {
	// dataLength 0..3 leaves no room for the 4-byte unreliable sequence.
	// The dataLength=0 case is followed by a Disconnect in the same
	// packet, which must not override the malformed count.
	for _, dataLength := range []uint32{0, 1, 2, 3} {
		t.Run(fmt.Sprintf("dataLength_%d", dataLength), func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			commandLength := uint32(CommandHeaderLength) + dataLength
			packet := photonHeader(0, 2)
			packet = append(packet, commandHeader(CommandTypeSendUnreliable, commandLength)...)
			packet = append(packet, make([]byte, dataLength)...)
			packet = append(packet, commandHeader(CommandTypeDisconnect, CommandHeaderLength)...)
			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if handler.events != 0 {
				t.Fatalf("events = %d, want 0 (unreliable body must not reach handler)", handler.events)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 1 {
				t.Fatalf("PacketsMalformed = %d, want 1", got)
			}
			if got := parser.Stats.GetPacketsProcessed(); got != 0 {
				t.Fatalf("PacketsProcessed = %d, want 0 (later Disconnect must not override malformed)", got)
			}
		})
	}
}

func buildFragmentPacket(body []byte) []byte {
	return buildFragmentPacketWithTotalLength(body, uint32(len(body)))
}

func buildFragmentPacketWithTotalLength(body []byte, totalLength uint32) []byte {
	return buildFragmentPacketWithOffset(body, totalLength, 0)
}

func buildFragmentPacketWithSeq(body []byte, totalLength, offset, startSeq uint32) []byte {
	frag := make([]byte, FragmentHeaderLength)
	binary.BigEndian.PutUint32(frag[0:4], startSeq)      // start sequence
	binary.BigEndian.PutUint32(frag[4:8], 1)             // fragment count
	binary.BigEndian.PutUint32(frag[8:12], 0)            // fragment number
	binary.BigEndian.PutUint32(frag[12:16], totalLength) // total length
	binary.BigEndian.PutUint32(frag[16:20], offset)      // fragment offset
	data := append(frag, body...)
	packet := append(photonHeader(0, 1), commandHeader(CommandTypeSendFragment, uint32(CommandHeaderLength+len(data)))...)
	return append(packet, data...)
}

func buildFragmentPacketWithOffset(body []byte, totalLength, offset uint32) []byte {
	return buildFragmentPacketWithSeq(body, totalLength, offset, 1)
}

// TestParserConcurrentFragmentPackets exercises handleSendFragment under
// concurrency: each goroutine reassembles its own two-fragment message on
// its own start sequence, so unlocked pendingFragments access races under
// -race (and can hit concurrent map writes without it).
func TestParserConcurrentFragmentPackets(t *testing.T) {
	const goroutines = 8
	const iterations = 50

	expected := make(map[byte]string, goroutines)
	bodies := make([][]byte, goroutines)
	for i := 0; i < goroutines; i++ {
		code := byte(i + 1)
		value := fmt.Sprintf("g%d", i)
		expected[code] = value
		body := []byte{0xF3, MessageTypeEventData, code}
		body = appendVarint(body, 1)
		body = append(body, 1, P18String)
		body = appendVarint(body, uint32(len(value)))
		body = append(body, value...)
		bodies[i] = body
	}

	handler := &concurrentHandler{expected: expected}
	parser := NewParser(handler)
	defer parser.Close()

	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			body := bodies[slot]
			half := uint32(len(body) / 2)
			total := uint32(len(body))
			for j := 0; j < iterations; j++ {
				seq := uint32(slot*10000 + j + 1)
				first := buildFragmentPacketWithSeq(body[:half], total, 0, seq)
				second := buildFragmentPacketWithSeq(body[half:], total, half, seq)
				if err := parser.ParsePacket(first); err != nil {
					handler.errors.Add(1)
				}
				if err := parser.ParsePacket(second); err != nil {
					handler.errors.Add(1)
				}
			}
		}(i)
	}
	wg.Wait()

	if got := handler.errors.Load(); got != 0 {
		t.Fatalf("concurrent fragment parse errors = %d, want 0", got)
	}
	if want := int64(goroutines * iterations); handler.delivered.Load() != want {
		t.Fatalf("delivered events = %d, want %d", handler.delivered.Load(), want)
	}
}

// TestFragmentedPacketAddWrittenInvariant pins the coverage-bitset
// accounting directly: disjoint inserts, adjacency bridging, left overlap,
// and duplicate recounting must return only newly covered bytes.
func TestFragmentedPacketAddWrittenInvariant(t *testing.T) {
	f := newFragmentedPacket(12)
	add := func(start, end, wantNewly int) {
		t.Helper()
		if got := f.addWritten(start, end); got != wantNewly {
			t.Fatalf("addWritten(%d,%d) newly = %d, want %d", start, end, got, wantNewly)
		}
	}

	add(10, 12, 2)
	add(0, 2, 2)
	add(4, 6, 2)
	add(2, 4, 2)
	add(5, 8, 2)
	add(8, 10, 2)
	add(0, 12, 0)

	g := newFragmentedPacket(12)
	if got := g.addWritten(2, 6); got != 4 {
		t.Fatalf("left-overlap setup newly = %d, want 4", got)
	}
	if got := g.addWritten(0, 3); got != 2 {
		t.Fatalf("left-overlap newly = %d, want 2 (bytes 0-1)", got)
	}
	if got := g.addWritten(1, 2); got != 0 {
		t.Fatalf("contained duplicate newly = %d, want 0", got)
	}
	// Byte 6 is still uncovered: an off-by-one at either end shows here.
	if got := g.addWritten(6, 7); got != 1 {
		t.Fatalf("single uncovered byte newly = %d, want 1", got)
	}
}

func TestParsePacket_FragmentReachesHandler(t *testing.T) {
	cases := []struct {
		name          string
		signature     byte
		body          []byte
		want          int
		wantMalformed uint64
	}{
		{name: "valid", signature: 0xF3, want: 1},
		{name: "invalid_signature", signature: 0x00, want: 0},
		{name: "invalid_signature_nonzero", signature: 0x01, want: 0},
		{
			name:          "malformed_reliable_body",
			body:          []byte{0xF3, MessageTypeEventData, 1, 0x01, 0x01, P18Float},
			want:          0,
			wantMalformed: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			body := tc.body
			if body == nil {
				body = reliableEventPayload(1, tc.signature, MessageTypeEventData, 1)
			}
			if err := parser.ParsePacket(buildFragmentPacket(body)); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if handler.events != tc.want {
				t.Fatalf("events = %d, want %d", handler.events, tc.want)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != tc.wantMalformed {
				t.Fatalf("PacketsMalformed = %d, want %d", got, tc.wantMalformed)
			}
		})
	}
}

func TestReleaseParametersKeepsCapAtLimit(t *testing.T) {
	parser := NewParser(&mockHandler{})
	defer parser.Close()

	buf := make(Parameters, 1, 1024)
	parser.releaseParameters(&buf)
	if buf == nil {
		t.Fatal("buffer at the retention limit was dropped")
	}
	// Assert the retained buffer directly: sync.Pool may discard an entry at
	// GC, so a later Get is not guaranteed to return this buffer.
	if cap(buf) != 1024 {
		t.Fatalf("retained cap=%d, want %d", cap(buf), 1024)
	}
}

// TestParsePacket_TwoByteInternalRequestCountsProcessed pins the accept
// side of handleSendReliable's len(data)<2 guard: a 2-byte body carrying
// only the signature and message type 6 is processed, not malformed.
func TestParsePacket_TwoByteInternalRequestCountsProcessed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := []byte{0xF3, MessageTypeInternalRequest}
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)
	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if got := parser.Stats.GetPacketsProcessed(); got != 1 {
		t.Fatalf("PacketsProcessed = %d, want 1 for 2-byte internal request", got)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 0 {
		t.Fatalf("PacketsMalformed = %d, want 0 for 2-byte internal request", got)
	}
}

// TestParsePacket_FragmentTotalLengthOneCompletes pins the accept side
// of the totalLength<=0 guard: a 1-byte totalLength fragment completes
// reassembly (the downstream reliable check then rejects the payload).
func TestParsePacket_FragmentTotalLengthOneCompletes(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	packet := buildFragmentPacketWithTotalLength([]byte{0xF3}, 1)
	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if got := parser.Stats.GetFragmentsCompleted(); got != 1 {
		t.Fatalf("FragmentsCompleted = %d, want 1 for totalLength=1 completion", got)
	}
	if got := parser.PendingFragmentsCount(); got != 0 {
		t.Fatalf("PendingFragmentsCount = %d, want 0", got)
	}
}

func TestParsePacket_ShortReliableBodyCountsMalformed(t *testing.T) {
	cases := []struct {
		name string
		body []byte
	}{
		{name: "missing_message_type", body: []byte{0xF3}},
		{name: "event_without_code", body: []byte{0xF3, MessageTypeEventData}},
		{name: "request_without_code", body: []byte{0xF3, MessageTypeOperationRequest}},
		{name: "response_too_short", body: []byte{0xF3, MessageTypeInternalResponse, 0x01}},
		{name: "operation_response_too_short", body: []byte{0xF3, MessageTypeOperationResponse, 0x01}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			packet := buildCommandPacket(CommandTypeSendReliable, nil, tc.body)
			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if handler.events != 0 || handler.requests != 0 || handler.responses != 0 {
				t.Fatalf("handler called for a truncated body: events=%d requests=%d responses=%d",
					handler.events, handler.requests, handler.responses)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 1 {
				t.Fatalf("PacketsMalformed = %d, want 1", got)
			}
		})
	}
}

// TestParsePacket_MalformedCommandBeforeDisconnectCountsMalformed verifies
// that a malformed reliable, unreliable or fragmented command ends the loop
// instead of letting a later Disconnect count the whole packet as processed.
func TestParsePacket_MalformedCommandBeforeDisconnectCountsMalformed(t *testing.T) {
	malformedFragment := make([]byte, FragmentHeaderLength)
	binary.BigEndian.PutUint32(malformedFragment[0:4], 1)   // start sequence
	binary.BigEndian.PutUint32(malformedFragment[4:8], 1)   // fragment count
	binary.BigEndian.PutUint32(malformedFragment[8:12], 0)  // fragment number
	binary.BigEndian.PutUint32(malformedFragment[12:16], 1) // total length
	binary.BigEndian.PutUint32(malformedFragment[16:20], 0) // fragment offset
	// Completes the fragment, but the 1-byte reliable body is malformed.
	malformedFragment = append(malformedFragment, 0xF3)

	cases := []struct {
		name        string
		commandType byte
		data        []byte
	}{
		{name: "reliable", commandType: CommandTypeSendReliable, data: []byte{0xF3}},
		{name: "unreliable", commandType: CommandTypeSendUnreliable, data: append(make([]byte, 4), 0xF3)},
		{name: "fragment", commandType: CommandTypeSendFragment, data: malformedFragment},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			packet := photonHeader(0, 2)
			packet = append(packet, commandHeader(tc.commandType, uint32(CommandHeaderLength+len(tc.data)))...)
			packet = append(packet, tc.data...)
			packet = append(packet, commandHeader(CommandTypeDisconnect, CommandHeaderLength)...)

			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 1 {
				t.Fatalf("PacketsMalformed = %d, want 1", got)
			}
			if got := parser.Stats.GetPacketsProcessed(); got != 0 {
				t.Fatalf("PacketsProcessed = %d, want 0 (later Disconnect must not override malformed)", got)
			}
		})
	}
}

func TestParsePacket_FragmentHeaderTooShortCountsMalformed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// One byte short of a full header, but with a positive totalLength so the
	// length guard is the only reason the fragment is rejected.
	short := make([]byte, FragmentHeaderLength-1)
	binary.BigEndian.PutUint32(short[12:16], 1)

	packet := buildCommandPacket(CommandTypeSendFragment, nil, short)
	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 1 {
		t.Fatalf("PacketsMalformed = %d, want 1", got)
	}
}

func TestParsePacket_FragmentTotalLengthOutOfRangeCountsMalformed(t *testing.T) {
	cases := []struct {
		name        string
		totalLength uint32
		body        []byte
	}{
		{name: "zero", totalLength: 0},
		{name: "negative", totalLength: ^uint32(0)},
		// Non-empty body with an explicit over-cap totalLength field, so
		// only the upper-bound half of the range check can reject it.
		{name: "over_10MiB", totalLength: 10*1024*1024 + 1, body: []byte{0xF3}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			if err := parser.ParsePacket(buildFragmentPacketWithTotalLength(tc.body, tc.totalLength)); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 1 {
				t.Fatalf("PacketsMalformed = %d, want 1 for totalLength %d", got, tc.totalLength)
			}
			if got := parser.Stats.GetFragmentsCompleted(); got != 0 {
				t.Fatalf("FragmentsCompleted = %d, want 0 for totalLength %d", got, tc.totalLength)
			}
		})
	}

	// Exactly at the 10MiB cap the fragment is admitted as pending: only a
	// strictly greater totalLength is out of range.
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()
	if err := parser.ParsePacket(buildFragmentPacketWithTotalLength([]byte{0xF3}, 10*1024*1024)); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 0 {
		t.Fatalf("PacketsMalformed = %d, want 0 for exactly-10MiB totalLength", got)
	}
	if got := parser.PendingFragmentsCount(); got != 1 {
		t.Fatalf("PendingFragmentsCount = %d, want 1 (at-cap fragment admitted)", got)
	}
}

// TestParsePacket_FragmentTotalLengthAtLimitAccepted verifies that a
// fragment whose totalLength is exactly the 10MiB cap is accepted (pending),
// not counted malformed: the range guard rejects only strictly greater.
func TestParsePacket_FragmentTotalLengthAtLimitAccepted(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	packet := buildFragmentPacketWithTotalLength([]byte{0xF3}, 10*1024*1024)
	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 0 {
		t.Fatalf("PacketsMalformed = %d, want 0 at exactly 10MiB totalLength", got)
	}
	if got := parser.Stats.GetPacketsProcessed(); got != 1 {
		t.Fatalf("PacketsProcessed = %d, want 1", got)
	}
	if got := parser.PendingFragmentsCount(); got != 1 {
		t.Fatalf("PendingFragmentsCount = %d, want 1 (at-limit fragment held pending)", got)
	}
	if handler.events != 0 {
		t.Fatalf("events = %d, want 0 (incomplete fragment not delivered)", handler.events)
	}
}

// seedPendingBytes recomputes the admission counter from entries a test
// inserted directly into pendingFragments, bypassing admission accounting.
func seedPendingBytes(parser *Parser) {
	var total int64
	for _, frag := range parser.pendingFragments {
		total += pendingCost(frag.totalLength)
	}
	parser.pendingBytes = total
}

// TestParsePacket_FragmentPendingCapCountsMalformed verifies that creating
// a new pending reassembly beyond the global count/byte caps is rejected
// before allocation and counts as malformed, instead of retaining an
// unbounded number of totalLength-sized payloads until the TTL.
func TestParsePacket_FragmentPendingCapCountsMalformed(t *testing.T) {
	t.Run("count_cap", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		for i := 0; i < 1024; i++ {
			parser.pendingFragments[int32(1000+i)] = &fragmentedPacket{
				totalLength: 100,
				payload:     make([]byte, 100),
				createdAt:   time.Now(),
			}
		}

		packet := buildFragmentPacketWithSeq([]byte{0xF3}, 100, 0, 9999)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket: %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 1 {
			t.Fatalf("PacketsMalformed = %d, want 1 at pending count cap", got)
		}
		if got := parser.PendingFragmentsCount(); got != 1024 {
			t.Fatalf("PendingFragmentsCount = %d, want 1024 (no entry created past cap)", got)
		}
	})

	t.Run("bytes_cap", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		// Each seeded entry charges totalLength + bitset (56MiB + 7MiB),
		// so the seeds total 126MiB; a new 4MiB entry charges 4.5MiB and
		// pushes the aggregate over the 128MiB cap.
		for i := 0; i < 2; i++ {
			parser.pendingFragments[int32(2000+i)] = &fragmentedPacket{
				totalLength: 56 * 1024 * 1024,
				createdAt:   time.Now(),
			}
		}

		seedPendingBytes(parser)

		packet := buildFragmentPacketWithSeq([]byte{0xF3}, 4*1024*1024, 0, 9999)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket: %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 1 {
			t.Fatalf("PacketsMalformed = %d, want 1 at pending bytes cap", got)
		}
		if got := parser.PendingFragmentsCount(); got != 2 {
			t.Fatalf("PendingFragmentsCount = %d, want 2 (no entry created past cap)", got)
		}
	})

	// Accept-side boundaries: a new entry that exactly fills the last
	// slot / the byte cap is admitted. The dangerous direction stays
	// pinned by the rejection subtests above.
	t.Run("count_last_slot_accepted", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		for i := 0; i < 1023; i++ {
			parser.pendingFragments[int32(1000+i)] = newFragmentedPacket(100)
		}

		packet := buildFragmentPacketWithSeq([]byte{0xF3}, 100, 0, 9999)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket: %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 0 {
			t.Fatalf("PacketsMalformed = %d, want 0 (1024th entry admitted)", got)
		}
		if got := parser.PendingFragmentsCount(); got != 1024 {
			t.Fatalf("PendingFragmentsCount = %d, want 1024", got)
		}
	})

	t.Run("bytes_exact_fit_accepted", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		// Admission cost includes the coverage bitset: the large seed
		// charges 119304632 + 14913079 = 134217711, the four 1-byte
		// seeds charge 2 each, and the new 8-byte entry charges 9 —
		// exactly the 128MiB cap.
		parser.pendingFragments[2000] = &fragmentedPacket{
			totalLength: 119304632,
			createdAt:   time.Now(),
		}
		for i := 0; i < 4; i++ {
			parser.pendingFragments[int32(2001+i)] = &fragmentedPacket{
				totalLength: 1,
				createdAt:   time.Now(),
			}
		}

		seedPendingBytes(parser)

		packet := buildFragmentPacketWithSeq([]byte{0xF3}, 8, 0, 9999)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket: %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 0 {
			t.Fatalf("PacketsMalformed = %d, want 0 (exact-fit entry admitted)", got)
		}
		if got := parser.PendingFragmentsCount(); got != 6 {
			t.Fatalf("PendingFragmentsCount = %d, want 6", got)
		}
	})

	// Caps gate only NEW entries: a fragment for an existing sequence
	// continues and completes its message even when the aggregate caps
	// are full.
	t.Run("existing_entry_continues_at_cap", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 1)
		half := len(body) / 2
		target := newFragmentedPacket(int32(len(body)))
		copy(target.payload, body[:half])
		target.bytesWritten = target.addWritten(0, half)
		parser.pendingFragments[2000] = target
		for i := 0; i < 1023; i++ {
			parser.pendingFragments[int32(3000+i)] = newFragmentedPacket(100)
		}

		seedPendingBytes(parser)

		packet := buildFragmentPacketWithSeq(body[half:], uint32(len(body)), uint32(half), 2000)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket: %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 0 {
			t.Fatalf("PacketsMalformed = %d, want 0 (existing entry completes at cap)", got)
		}
		if handler.events != 1 {
			t.Fatalf("events = %d, want 1 (existing entry retained and completed)", handler.events)
		}
		if got := parser.PendingFragmentsCount(); got != 1023 {
			t.Fatalf("PendingFragmentsCount = %d, want 1023 (completed entry deleted)", got)
		}
	})

	// The byte cap likewise gates only NEW entries: an existing entry
	// completes even when the aggregate byte cost is already at cap.
	t.Run("existing_entry_continues_at_byte_cap", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 1)
		half := len(body) / 2
		target := newFragmentedPacket(int32(len(body)))
		copy(target.payload, body[:half])
		target.bytesWritten = target.addWritten(0, half)
		parser.pendingFragments[2000] = target
		// One filler whose admission cost (payload + bitset =
		// 119304640 + 14913080) brings the aggregate within one entry
		// of the cap, so re-charging the existing entry would exceed it.
		parser.pendingFragments[3000] = &fragmentedPacket{
			totalLength: 119304640,
			createdAt:   time.Now(),
		}

		seedPendingBytes(parser)

		packet := buildFragmentPacketWithSeq(body[half:], uint32(len(body)), uint32(half), 2000)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket: %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 0 {
			t.Fatalf("PacketsMalformed = %d, want 0 (existing entry completes at byte cap)", got)
		}
		if handler.events != 1 {
			t.Fatalf("events = %d, want 1 (existing entry retained and completed)", handler.events)
		}
	})

	// The new entry's own bitset bytes are charged: seeds cost
	// 134217718, a 9-byte entry costs 9+2=11, total 134217729 > cap.
	// Dropping the new entry's bitset term (or flooring its ceil)
	// would admit it.
	t.Run("bytes_new_entry_bitset_charged", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		parser.pendingFragments[2000] = &fragmentedPacket{
			totalLength: 119304638,
			createdAt:   time.Now(),
		}

		seedPendingBytes(parser)

		packet := buildFragmentPacketWithSeq(make([]byte, 9), 9, 0, 9999)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket: %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 1 {
			t.Fatalf("PacketsMalformed = %d, want 1 (new entry bitset charged)", got)
		}
		if got := parser.PendingFragmentsCount(); got != 1 {
			t.Fatalf("PendingFragmentsCount = %d, want 1 (no entry created past cap)", got)
		}
	})

	// The running counter is released when an entry completes: after
	// the target completes, a new entry that only fits because of the
	// release is admitted.
	t.Run("slot_freed_on_completion", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 1)
		half := len(body) / 2
		target := newFragmentedPacket(int32(len(body)))
		copy(target.payload, body[:half])
		target.bytesWritten = target.addWritten(0, half)
		parser.pendingFragments[2000] = target
		parser.pendingFragments[3000] = &fragmentedPacket{
			totalLength: 119304632,
			createdAt:   time.Now(),
		}
		seedPendingBytes(parser)

		complete := buildFragmentPacketWithSeq(body[half:], uint32(len(body)), uint32(half), 2000)
		if err := parser.ParsePacket(complete); err != nil {
			t.Fatalf("ParsePacket(complete): %v", err)
		}
		if handler.events != 1 {
			t.Fatalf("events = %d, want 1 (target completed and freed its charge)", handler.events)
		}
		if got := parser.pendingBytes; got != 134217711 {
			t.Fatalf("pendingBytes = %d, want 134217711 (only the filler charge remains)", got)
		}

		// Seeded cost 134217711 + target 7; after release a 9-byte entry
		// (cost 11) fits under the cap, before release it would not.
		packet := buildFragmentPacketWithSeq([]byte{0xF3}, 9, 0, 9999)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket(new): %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 0 {
			t.Fatalf("PacketsMalformed = %d, want 0 (completion released the charge)", got)
		}
		if got := parser.PendingFragmentsCount(); got != 2 {
			t.Fatalf("PendingFragmentsCount = %d, want 2 (filler + new entry)", got)
		}
	})

	// Expiry likewise releases the charge: after cleanup removes the
	// expired filler, a new entry that only fits because of the
	// release is admitted.
	t.Run("slot_freed_on_expiry", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		parser.pendingFragments[2000] = &fragmentedPacket{
			totalLength: 119304638,
			createdAt:   time.Now().Add(-2 * FragmentTTL),
		}
		seedPendingBytes(parser)
		parser.cleanupExpiredFragments()
		if got := parser.PendingFragmentsCount(); got != 0 {
			t.Fatalf("PendingFragmentsCount = %d, want 0 after expiry cleanup", got)
		}
		if got := parser.pendingBytes; got != 0 {
			t.Fatalf("pendingBytes = %d, want 0 after expiry release", got)
		}

		packet := buildFragmentPacketWithSeq([]byte{0xF3}, 9, 0, 9999)
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("ParsePacket: %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 0 {
			t.Fatalf("PacketsMalformed = %d, want 0 (expiry released the charge)", got)
		}
		if got := parser.PendingFragmentsCount(); got != 1 {
			t.Fatalf("PendingFragmentsCount = %d, want 1 (new entry admitted)", got)
		}
	})

	// Creation charges the counter: seeds cost cap-11, the first real
	// admission (cost 11) fills the cap exactly, and a second real
	// admission is then rejected only because creation charged it.
	t.Run("charge_on_create", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		parser.pendingFragments[2000] = &fragmentedPacket{
			totalLength: 119304637,
			createdAt:   time.Now(),
		}
		seedPendingBytes(parser)

		first := buildFragmentPacketWithSeq([]byte{0xF3}, 9, 0, 9999)
		if err := parser.ParsePacket(first); err != nil {
			t.Fatalf("ParsePacket(first): %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 0 {
			t.Fatalf("PacketsMalformed = %d, want 0 (first entry fills the cap exactly)", got)
		}
		if got := parser.pendingBytes; got != 134217728 {
			t.Fatalf("pendingBytes = %d, want 134217728 (seed 134217717 + charged 11)", got)
		}

		second := buildFragmentPacketWithSeq([]byte{0xF3}, 9, 0, 9998)
		if err := parser.ParsePacket(second); err != nil {
			t.Fatalf("ParsePacket(second): %v", err)
		}
		if got := parser.Stats.GetPacketsMalformed(); got != 1 {
			t.Fatalf("PacketsMalformed = %d, want 1 (creation charge counts)", got)
		}
		if got := parser.PendingFragmentsCount(); got != 2 {
			t.Fatalf("PendingFragmentsCount = %d, want 2 (seed + first entry)", got)
		}
	})
}

// TestParsePacket_FragmentOffsetOutOfBoundsCountsMalformed verifies that a
// fragment whose payload does not fit totalLength is malformed, not silently
// kept pending: totalLength 10 with a 20-byte fragment at offset 0.
func TestParsePacket_FragmentOffsetOutOfBoundsCountsMalformed(t *testing.T) {
	// Both cases overflow totalLength=10: the first by length alone at
	// offset 0, the second only when the offset is counted (6+5 > 10).
	cases := []struct {
		name        string
		bodyLength  int
		offset      uint32
		totalLength uint32
	}{
		{name: "offset_zero_length_overflow", bodyLength: 20, offset: 0, totalLength: 10},
		{name: "offset_positive_overflow", bodyLength: 5, offset: 6, totalLength: 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			packet := buildFragmentPacketWithOffset(make([]byte, tc.bodyLength), tc.totalLength, tc.offset)
			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 1 {
				t.Fatalf("PacketsMalformed = %d, want 1", got)
			}
			if got := parser.Stats.GetPacketsProcessed(); got != 0 {
				t.Fatalf("PacketsProcessed = %d, want 0", got)
			}
			if got := parser.PendingFragmentsCount(); got != 0 {
				t.Fatalf("PendingFragmentsCount = %d, want 0", got)
			}
		})
	}
}

// TestParsePacket_FragmentReassemblyAtOffset verifies the positive multi-
// fragment path: fragments arrive out of order and each is copied at its
// offset, so an append-at-bytesWritten copy would corrupt the payload.
func TestParsePacket_FragmentReassemblyAtOffset(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 7)
	const split = 2
	total := uint32(len(body))

	// The tail fragment arrives first.
	if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[split:], total, split)); err != nil {
		t.Fatalf("tail fragment: %v", err)
	}
	if handler.events != 0 {
		t.Fatalf("events = %d, want 0 before completion", handler.events)
	}
	if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[:split], total, 0)); err != nil {
		t.Fatalf("head fragment: %v", err)
	}

	if handler.events != 1 || handler.lastEventParams != 1 {
		t.Fatalf("events=%d params=%d, want 1/1 after reassembly", handler.events, handler.lastEventParams)
	}
	if got := parser.Stats.GetFragmentsCompleted(); got != 1 {
		t.Fatalf("FragmentsCompleted = %d, want 1", got)
	}
	if got := parser.PendingFragmentsCount(); got != 0 {
		t.Fatalf("PendingFragmentsCount = %d, want 0 after completion", got)
	}
}

// TestParsePacket_DuplicateFragmentDoesNotComplete verifies that a repeated
// fragment does not advance the written-byte count and cannot complete a
// message with a zero-filled gap.
func TestParsePacket_DuplicateFragmentDoesNotComplete(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 7)
	const split = 3
	total := uint32(len(body))

	first := buildFragmentPacketWithOffset(body[:split], total, 0)
	if err := parser.ParsePacket(first); err != nil {
		t.Fatalf("first fragment: %v", err)
	}
	// Repeating the same fragment must not count its bytes twice.
	if err := parser.ParsePacket(first); err != nil {
		t.Fatalf("duplicate fragment: %v", err)
	}
	if handler.events != 0 {
		t.Fatalf("duplicate fragment completed the message: events=%d", handler.events)
	}

	if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[split:], total, split)); err != nil {
		t.Fatalf("second fragment: %v", err)
	}
	if handler.events != 1 || handler.lastEventParams != 1 {
		t.Fatalf("events=%d params=%d, want 1/1 after the real second fragment", handler.events, handler.lastEventParams)
	}
}

// TestParsePacket_OverlappingAndGapFragmentsDoNotCompleteEarly verifies that
// only newly covered bytes advance completion: an extending overlap must not
// double-count, and a disjoint tail must not paper over the middle gap.
func TestParsePacket_OverlappingAndGapFragmentsDoNotCompleteEarly(t *testing.T) {
	body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 7) // 6 bytes
	total := uint32(len(body))

	t.Run("overlapping_extend", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[:4], total, 0)); err != nil {
			t.Fatalf("[0,4): %v", err)
		}
		if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[2:5], total, 2)); err != nil {
			t.Fatalf("[2,5): %v", err)
		}
		if handler.events != 0 || parser.PendingFragmentsCount() != 1 {
			t.Fatalf("completed early: events=%d pending=%d, want 0/1", handler.events, parser.PendingFragmentsCount())
		}
		if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[5:], total, 5)); err != nil {
			t.Fatalf("[5,6): %v", err)
		}
		if handler.events != 1 || handler.lastEventParams != 1 {
			t.Fatalf("events=%d params=%d, want 1/1 after final byte", handler.events, handler.lastEventParams)
		}
	})

	t.Run("disjoint_gap_then_filler", func(t *testing.T) {
		handler := &mockHandler{}
		parser := NewParser(handler)
		defer parser.Close()

		if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[:2], total, 0)); err != nil {
			t.Fatalf("[0,2): %v", err)
		}
		if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[4:], total, 4)); err != nil {
			t.Fatalf("[4,6): %v", err)
		}
		if handler.events != 0 || parser.PendingFragmentsCount() != 1 {
			t.Fatalf("completed across gap: events=%d pending=%d, want 0/1", handler.events, parser.PendingFragmentsCount())
		}
		if err := parser.ParsePacket(buildFragmentPacketWithOffset(body[2:4], total, 2)); err != nil {
			t.Fatalf("[2,4) filler: %v", err)
		}
		if handler.events != 1 || handler.lastEventParams != 1 {
			t.Fatalf("events=%d params=%d, want 1/1 after filler", handler.events, handler.lastEventParams)
		}
		if got := parser.PendingFragmentsCount(); got != 0 {
			t.Fatalf("PendingFragmentsCount = %d, want 0", got)
		}
	})
}

// TestParsePacket_FragmentTotalLengthMismatchCountsMalformed verifies that a
// second fragment for the same sequence cannot change totalLength and index
// past the payload allocated by the first fragment.
func TestParsePacket_FragmentTotalLengthMismatchCountsMalformed(t *testing.T) {
	// A second fragment must not change totalLength in either direction:
	// larger would copy past the allocated payload, smaller would mix a
	// shorter message into it.
	cases := []struct {
		name         string
		firstTotal   uint32
		secondTotal  uint32
		secondOffset uint32
	}{
		{name: "larger_incoming", firstTotal: 5, secondTotal: 10, secondOffset: 8},
		{name: "smaller_incoming", firstTotal: 10, secondTotal: 5, secondOffset: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			first := buildFragmentPacketWithTotalLength([]byte{0xF3}, tc.firstTotal)
			if err := parser.ParsePacket(first); err != nil {
				t.Fatalf("first ParsePacket: %v", err)
			}
			if got := parser.PendingFragmentsCount(); got != 1 {
				t.Fatalf("PendingFragmentsCount = %d, want 1", got)
			}

			second := buildFragmentPacketWithOffset([]byte{0xF3}, tc.secondTotal, tc.secondOffset)
			if err := parser.ParsePacket(second); err != nil {
				t.Fatalf("second ParsePacket: %v", err)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 1 {
				t.Fatalf("PacketsMalformed = %d, want 1", got)
			}
			// The first (incomplete) fragment packet counted as processed;
			// the mismatched second packet must not add another.
			if got := parser.Stats.GetPacketsProcessed(); got != 1 {
				t.Fatalf("PacketsProcessed = %d, want 1 (first fragment only)", got)
			}
			// The mismatch branch releases fragmentsMu: counting pending
			// fragments afterwards must return instead of blocking on a
			// still-locked mutex (and still report the first fragment).
			counts := make(chan int, 1)
			go func() { counts <- parser.PendingFragmentsCount() }()
			select {
			case got := <-counts:
				if got != 1 {
					t.Fatalf("PendingFragmentsCount = %d, want 1 after mismatch", got)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("PendingFragmentsCount blocked after mismatch: fragmentsMu left locked")
			}
		})
	}
}

// TestParsePacket_FragmentZeroLengthCountsMalformed verifies that a header-only
// fragment cannot allocate a totalLength-sized pending payload.
func TestParsePacket_FragmentZeroLengthCountsMalformed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	packet := buildFragmentPacketWithTotalLength(nil, 10)
	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 1 {
		t.Fatalf("PacketsMalformed = %d, want 1", got)
	}
	if got := parser.PendingFragmentsCount(); got != 0 {
		t.Fatalf("PendingFragmentsCount = %d, want 0", got)
	}
}

func TestParsePacket_MalformedRequestTableCountsMalformed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := []byte{0xF3, MessageTypeOperationRequest, 0x01, 0x01, 0x01, P18Float}
	if err := parser.ParsePacket(buildCommandPacket(CommandTypeSendReliable, nil, body)); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.requests != 0 {
		t.Fatalf("requests = %d, want 0", handler.requests)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 1 {
		t.Fatalf("PacketsMalformed = %d, want 1", got)
	}
}

func TestParsePacket_MalformedResponseTableCountsMalformed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := []byte{0xF3, MessageTypeInternalResponse, 0x01, 0x00, 0x00, 0x00, 0x01, 0x01, P18Float}
	if err := parser.ParsePacket(buildCommandPacket(CommandTypeSendReliable, nil, body)); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.responses != 0 {
		t.Fatalf("responses = %d, want 0", handler.responses)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 1 {
		t.Fatalf("PacketsMalformed = %d, want 1", got)
	}
}

func TestDecodeParametersScanErrorReleasesBuffer(t *testing.T) {
	pinPoolToOneP(t)

	// A scan error must return the acquired pooled buffer (cleared) instead
	// of losing it to a fresh allocation on the next parse.
	parser := NewParser(&mockHandler{})
	defer parser.Close()

	// Valid first parameter (its Blob lands in the pooled backing array),
	// then a string parameter claiming 50 bytes with only 2 present.
	data := []byte{2, 9, P18String, 0x01, 'z', 10, P18String, 50, 'a', 'b'}

	for range poolReuseAttempts {
		sentinel := make(Parameters, 0, 33)
		parser.paramPool.Put(&sentinel)

		if _, err := parser.decodeParameters(NewBufferReader(data)); err == nil {
			t.Fatal("decodeParameters accepted a truncated string parameter")
		}

		got := parser.paramPool.Get().(*Parameters)
		if len(*got) != 0 {
			t.Fatalf("released buffer len = %d, want 0", len(*got))
		}
		// The error path must clear the partially scanned entries before
		// returning the buffer: without assigning the partial result, the
		// valid first entry's Blob stays reachable in the pooled backing.
		for i, p := range (*got)[:2] {
			if p.ID != 0 || p.Kind != 0 || p.Blob != nil {
				t.Fatalf("pooled entry %d = %+v, want cleared after scan error", i, p)
			}
		}
		if got == &sentinel {
			return
		}
	}
	t.Fatalf("scan-error buffer never returned to the pool in %d attempts", poolReuseAttempts)
}

func TestReleaseParametersDropLogsInDebug(t *testing.T) {
	// Dropping an oversized pooled buffer is debug-logged with its capacity;
	// without debug it stays silent.
	capture := func(debug bool, buf *Parameters) string {
		parser := NewParser(&mockHandler{})
		defer parser.Close()
		parser.debug.Store(debug)

		old := os.Stdout
		r, w, _ := os.Pipe()
		os.Stdout = w
		parser.releaseParameters(buf)
		_ = w.Close()
		os.Stdout = old
		out, _ := io.ReadAll(r)
		return string(out)
	}

	big := make(Parameters, 0, maxPooledParameters+1)
	if out := capture(true, &big); !strings.Contains(out, "Dropping oversized") || !strings.Contains(out, "cap=1025") {
		t.Fatalf("debug release output = %q, want drop log with cap=1025", out)
	}
	big2 := make(Parameters, 0, maxPooledParameters+1)
	if out := capture(false, &big2); out != "" {
		t.Fatalf("non-debug release output = %q, want silence", out)
	}
}

func TestFragmentRejectionLogsInDebug(t *testing.T) {
	captureParse := func(parser *Parser, packet []byte) string {
		old := os.Stdout
		r, w, _ := os.Pipe()
		os.Stdout = w
		_ = parser.ParsePacket(packet)
		_ = w.Close()
		os.Stdout = old
		out, _ := io.ReadAll(r)
		return string(out)
	}

	t.Run("pending_count_cap", func(t *testing.T) {
		parser := NewParser(&mockHandler{})
		defer parser.Close()
		parser.debug.Store(true)
		for i := 0; i < maxPendingFragments; i++ {
			parser.pendingFragments[int32(1000+i)] = &fragmentedPacket{
				totalLength: 100,
				payload:     make([]byte, 100),
				createdAt:   time.Now(),
			}
		}
		out := captureParse(parser, buildFragmentPacketWithSeq([]byte{0xF3}, 100, 0, 9999))
		if !strings.Contains(out, "pending cap reached") {
			t.Fatalf("output = %q, want pending cap log", out)
		}
	})

	t.Run("total_length_mismatch", func(t *testing.T) {
		parser := NewParser(&mockHandler{})
		defer parser.Close()
		parser.debug.Store(true)
		parser.pendingFragments[555] = &fragmentedPacket{
			totalLength: 100,
			payload:     make([]byte, 100),
			createdAt:   time.Now(),
		}
		out := captureParse(parser, buildFragmentPacketWithSeq([]byte{0xF3}, 200, 0, 555))
		if !strings.Contains(out, "totalLength mismatch") {
			t.Fatalf("output = %q, want mismatch log", out)
		}
	})

	t.Run("pending_bytes_cap", func(t *testing.T) {
		parser := NewParser(&mockHandler{})
		defer parser.Close()
		parser.debug.Store(true)
		for i := 0; i < 2; i++ {
			parser.pendingFragments[int32(2000+i)] = &fragmentedPacket{
				totalLength: 56 * 1024 * 1024,
				createdAt:   time.Now(),
			}
		}
		seedPendingBytes(parser)
		out := captureParse(parser, buildFragmentPacketWithSeq([]byte{0xF3}, 4*1024*1024, 0, 9999))
		if !strings.Contains(out, "pending bytes cap reached") {
			t.Fatalf("output = %q, want pending bytes cap log", out)
		}
	})

	// Without debug, none of the rejection logs may print.
	t.Run("pending_count_cap_silent_without_debug", func(t *testing.T) {
		parser := NewParser(&mockHandler{})
		defer parser.Close()
		for i := 0; i < maxPendingFragments; i++ {
			parser.pendingFragments[int32(1000+i)] = &fragmentedPacket{
				totalLength: 100,
				payload:     make([]byte, 100),
				createdAt:   time.Now(),
			}
		}
		out := captureParse(parser, buildFragmentPacketWithSeq([]byte{0xF3}, 100, 0, 9999))
		if strings.Contains(out, "pending cap reached") {
			t.Fatalf("output = %q, want silence without debug", out)
		}
	})

	t.Run("pending_bytes_cap_silent_without_debug", func(t *testing.T) {
		parser := NewParser(&mockHandler{})
		defer parser.Close()
		for i := 0; i < 2; i++ {
			parser.pendingFragments[int32(2000+i)] = &fragmentedPacket{
				totalLength: 56 * 1024 * 1024,
				createdAt:   time.Now(),
			}
		}
		seedPendingBytes(parser)
		out := captureParse(parser, buildFragmentPacketWithSeq([]byte{0xF3}, 4*1024*1024, 0, 9999))
		if strings.Contains(out, "pending bytes cap reached") {
			t.Fatalf("output = %q, want silence without debug", out)
		}
	})

	t.Run("mismatch_silent_without_debug", func(t *testing.T) {
		parser := NewParser(&mockHandler{})
		defer parser.Close()
		parser.pendingFragments[555] = &fragmentedPacket{
			totalLength: 100,
			payload:     make([]byte, 100),
			createdAt:   time.Now(),
		}
		out := captureParse(parser, buildFragmentPacketWithSeq([]byte{0xF3}, 200, 0, 555))
		if strings.Contains(out, "totalLength mismatch") {
			t.Fatalf("output = %q, want silence without debug", out)
		}
	})
}

func TestSubPendingCostClampReportsCharge(t *testing.T) {
	// The zero clamp engages only for entries inserted bypassing admission
	// accounting; the clamped charge is reported to the caller so it can
	// be debug-logged after unlocking, keeping an accounting asymmetry
	// visible instead of silently over-admitting.
	parser := NewParser(&mockHandler{})
	defer parser.Close()

	if got := parser.subPendingCost(100); got != pendingCost(100) {
		t.Fatalf("clamped charge = %d, want %d", got, pendingCost(100))
	}
	if parser.pendingBytes != 0 {
		t.Fatalf("pendingBytes = %d, want clamped 0", parser.pendingBytes)
	}
	if got := parser.subPendingCost(100); got != pendingCost(100) {
		t.Fatalf("second clamped charge = %d, want %d", got, pendingCost(100))
	}
	parser.pendingBytes = pendingCost(100)
	if got := parser.subPendingCost(100); got != 0 {
		t.Fatalf("balanced release charge = %d, want 0", got)
	}
	if parser.pendingBytes != 0 {
		t.Fatalf("pendingBytes = %d, want 0 after balanced release", parser.pendingBytes)
	}

	captureStdout := func(fn func()) string {
		old := os.Stdout
		r, w, _ := os.Pipe()
		os.Stdout = w
		fn()
		_ = w.Close()
		os.Stdout = old
		out, _ := io.ReadAll(r)
		return string(out)
	}

	// Both production callers must surface the clamped charge in their
	// debug log; discarding the returned charge at either site would
	// silently hide the accounting asymmetry.
	t.Run("cleanup_logs_clamp", func(t *testing.T) {
		p := NewParser(&mockHandler{})
		defer p.Close()
		p.debug.Store(true)
		p.pendingFragments[42] = &fragmentedPacket{
			totalLength: 100,
			payload:     make([]byte, 100),
			createdAt:   time.Now().Add(-time.Hour),
		}
		out := captureStdout(p.cleanupExpiredFragments)
		if !strings.Contains(out, "underflow clamped") {
			t.Fatalf("output = %q, want clamp log", out)
		}
		if got := p.PendingFragmentsCount(); got != 0 {
			t.Fatalf("PendingFragmentsCount = %d, want 0 after expiry", got)
		}
	})

	t.Run("completion_logs_clamp", func(t *testing.T) {
		handler := &mockHandler{}
		p := NewParser(handler)
		defer p.Close()
		p.debug.Store(true)
		body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 7)
		total := uint32(len(body))
		p.pendingFragments[777] = newFragmentedPacket(int32(total))
		out := captureStdout(func() {
			_ = p.ParsePacket(buildFragmentPacketWithSeq(body, total, 0, 777))
		})
		if !strings.Contains(out, "underflow clamped") {
			t.Fatalf("output = %q, want clamp log", out)
		}
		if handler.events != 1 {
			t.Fatalf("events = %d, want 1 (fragment completed)", handler.events)
		}
	})

	// With debug disabled, neither caller may print the clamp log, while
	// expiry and completion still happen.
	t.Run("cleanup_silent_without_debug", func(t *testing.T) {
		p := NewParser(&mockHandler{})
		defer p.Close()
		p.pendingFragments[42] = &fragmentedPacket{
			totalLength: 100,
			payload:     make([]byte, 100),
			createdAt:   time.Now().Add(-time.Hour),
		}
		out := captureStdout(p.cleanupExpiredFragments)
		if strings.Contains(out, "underflow clamped") {
			t.Fatalf("output = %q, want silence without debug", out)
		}
		if got := p.PendingFragmentsCount(); got != 0 {
			t.Fatalf("PendingFragmentsCount = %d, want 0 after expiry", got)
		}
	})

	t.Run("completion_silent_without_debug", func(t *testing.T) {
		handler := &mockHandler{}
		p := NewParser(handler)
		defer p.Close()
		body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 7)
		total := uint32(len(body))
		p.pendingFragments[777] = newFragmentedPacket(int32(total))
		out := captureStdout(func() {
			_ = p.ParsePacket(buildFragmentPacketWithSeq(body, total, 0, 777))
		})
		if strings.Contains(out, "underflow clamped") {
			t.Fatalf("output = %q, want silence without debug", out)
		}
		if handler.events != 1 {
			t.Fatalf("events = %d, want 1 (fragment completed)", handler.events)
		}
	})
}

func TestParsePacket_UnreliableMalformedParamsCountsMalformed(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// A well-formed unreliable envelope carrying an event whose parameter
	// table is truncated (string claims 50 bytes, one present). The
	// reliable dispatch must surface the failure as malformed instead of
	// quietly counting the packet processed.
	body := []byte{0xF3, MessageTypeEventData, 1}
	body = appendVarint(body, 1)
	body = append(body, 1, P18String, 50, 'a')
	packet := buildCommandPacket(CommandTypeSendUnreliable, []byte{0, 0, 0, 7}, body)
	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.events != 0 {
		t.Fatalf("events = %d, want 0 (handler suppressed on malformed table)", handler.events)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 1 {
		t.Fatalf("PacketsMalformed = %d, want 1", got)
	}
	if got := parser.Stats.GetPacketsProcessed(); got != 0 {
		t.Fatalf("PacketsProcessed = %d, want 0", got)
	}
}

func TestParsePacket_FragmentOutOfBoundsCountsMalformed(t *testing.T) {
	cases := []struct {
		name         string
		totalLength  uint32
		offset       uint32
		fragmentData []byte
	}{
		{name: "offset_equals_total", totalLength: 10, offset: 10, fragmentData: []byte{0xF3}},
		{name: "zero_length_at_total", totalLength: 10, offset: 10, fragmentData: []byte{}},
		{name: "offset_plus_length_over_total", totalLength: 10, offset: 8, fragmentData: []byte{0xF3, 0x00, 0x00}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := &mockHandler{}
			parser := NewParser(handler)
			defer parser.Close()

			packet := buildFragmentPacketWithOffset(tc.fragmentData, tc.totalLength, tc.offset)
			if err := parser.ParsePacket(packet); err != nil {
				t.Fatalf("ParsePacket: %v", err)
			}
			if handler.events != 0 {
				t.Fatalf("events = %d, want 0", handler.events)
			}
			if got := parser.Stats.GetPacketsMalformed(); got != 1 {
				t.Fatalf("PacketsMalformed = %d, want 1", got)
			}
			if got := parser.Stats.GetPacketsProcessed(); got != 0 {
				t.Fatalf("PacketsProcessed = %d, want 0", got)
			}
			if got := parser.PendingFragmentsCount(); got != 0 {
				t.Fatalf("PendingFragmentsCount = %d, want 0 (no pending entry created)", got)
			}
		})
	}
}

// TestParsePacket_TwoValidCommandsBothDelivered pins that a packet bundling
// two commands delivers both: a loop capped at the first command would
// silently drop the second.
func TestParsePacket_TwoValidCommandsBothDelivered(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body1 := reliableEventPayload(1, 0xF3, MessageTypeEventData, 1)
	body2 := reliableEventPayload(1, 0xF3, MessageTypeEventData, 2)
	packet := photonHeader(0, 2)
	packet = append(packet, commandHeader(CommandTypeSendReliable, uint32(CommandHeaderLength+len(body1)))...)
	packet = append(packet, body1...)
	packet = append(packet, commandHeader(CommandTypeSendReliable, uint32(CommandHeaderLength+len(body2)))...)
	packet = append(packet, body2...)

	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.events != 2 {
		t.Fatalf("events = %d, want 2 (both commands delivered)", handler.events)
	}
	if got := parser.Stats.GetPacketsProcessed(); got != 1 {
		t.Fatalf("PacketsProcessed = %d, want 1 (one packet, two commands)", got)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 0 {
		t.Fatalf("PacketsMalformed = %d, want 0", got)
	}
}

// TestParsePacket_UnknownCommandSkippedThenValidDelivered pins the default
// branch skip: an unknown command carrying a payload is skipped by its
// dataLength, and the following valid command is still delivered.
func TestParsePacket_UnknownCommandSkippedThenValidDelivered(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := reliableEventPayload(1, 0xF3, MessageTypeEventData, 3)
	packet := photonHeader(0, 2)
	packet = append(packet, commandHeader(99, CommandHeaderLength+4)...)
	packet = append(packet, 0xAA, 0xBB, 0xCC, 0xDD)
	packet = append(packet, commandHeader(CommandTypeSendReliable, uint32(CommandHeaderLength+len(body)))...)
	packet = append(packet, body...)

	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.events != 1 {
		t.Fatalf("events = %d, want 1 (valid command after unknown delivered)", handler.events)
	}
	if got := parser.Stats.GetPacketsMalformed(); got != 0 {
		t.Fatalf("PacketsMalformed = %d, want 0", got)
	}
}

// TestParserSetDebugConcurrentWithParse toggles debug output while packets
// are parsed on other goroutines; run with -race it catches unsynchronized
// access to the debug flag. The sequential tail pins the Store/Load wiring:
// the signature-skip log appears only while debug is enabled.
func TestParserSetDebugConcurrentWithParse(t *testing.T) {
	handler := &concurrentHandler{expected: map[byte]string{1: "x"}}
	parser := NewParser(handler)
	defer parser.Close()

	packet := buildStringEventPacket(1, "x")
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = parser.ParsePacket(packet)
			}
		}()
	}
	for i := 0; i < 200; i++ {
		parser.SetDebug(i%2 == 0)
	}
	wg.Wait()
	if handler.delivered.Load() == 0 {
		t.Fatal("no events delivered during concurrent SetDebug toggling")
	}

	capture := func() string {
		old := os.Stdout
		r, w, _ := os.Pipe()
		os.Stdout = w
		_ = parser.ParsePacket(buildCommandPacket(CommandTypeSendReliable, nil, reliableEventPayload(1, 0x00, MessageTypeEventData, 1)))
		_ = w.Close()
		os.Stdout = old
		out, _ := io.ReadAll(r)
		return string(out)
	}
	parser.SetDebug(true)
	if out := capture(); !strings.Contains(out, "Skipping non-reliable signature") {
		t.Fatalf("debug=true output = %q, want signature-skip log", out)
	}
	parser.SetDebug(false)
	if out := capture(); strings.Contains(out, "Skipping non-reliable signature") {
		t.Fatalf("debug=false output = %q, want silence", out)
	}

	// The decodeEventData debug guard must fire only while debug is on.
	captureEvent := func() string {
		old := os.Stdout
		r, w, _ := os.Pipe()
		os.Stdout = w
		_ = parser.ParsePacket(buildStringEventPacket(1, "x"))
		_ = w.Close()
		os.Stdout = old
		out, _ := io.ReadAll(r)
		return string(out)
	}
	parser.SetDebug(true)
	if out := captureEvent(); !strings.Contains(out, "[Photon] Event:") {
		t.Fatalf("debug=true event output = %q, want Event log", out)
	}
	parser.SetDebug(false)
	if out := captureEvent(); strings.Contains(out, "[Photon] Event:") {
		t.Fatalf("debug=false event output = %q, want silence", out)
	}
}
