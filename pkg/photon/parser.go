// Package photon implements the Photon Engine network protocol parser.
// Albion Online uses Photon Engine for all game networking.
package photon

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// Header sizes
	PhotonHeaderLength   = 12
	CommandHeaderLength  = 12
	FragmentHeaderLength = 20

	// Command types
	CommandTypeDisconnect     = 4
	CommandTypeSendReliable   = 6
	CommandTypeSendUnreliable = 7
	CommandTypeSendFragment   = 8

	// Message types
	MessageTypeOperationRequest  = 2
	MessageTypeOperationResponse = 3
	MessageTypeEventData         = 4
	MessageTypeInternalRequest   = 6
	MessageTypeInternalResponse  = 7

	// Fragment cleanup settings
	FragmentTTL             = 30 * time.Second // Fragments expire after 30s
	FragmentCleanupInterval = 10 * time.Second // Cleanup runs every 10s
)

// PhotonHandler is called when a Photon message is decoded.
//
// The Params value is only valid for the duration of the call. Handlers must
// not retain it or any Parameter.Blob view after returning.
type PhotonHandler interface {
	OnRequest(operationCode byte, parameters Params)
	OnResponse(operationCode byte, returnCode int16, debugMessage string, parameters Params)
	OnEvent(eventCode byte, parameters Params)
}

// Parser parses Photon protocol packets
type Parser struct {
	handler          PhotonHandler
	pendingFragments map[int32]*fragmentedPacket
	pendingBytes     int64        // Aggregate pendingCost over pendingFragments; fragmentsMu
	fragmentsMu      sync.RWMutex // Protects pendingFragments and pendingBytes
	debug            atomic.Bool
	stopCleanup      chan struct{}  // Signal to stop cleanup goroutine
	closeOnce        sync.Once      // Ensures Close is idempotent
	wg               sync.WaitGroup // Tracks cleanupLoop goroutine
	recent           *recentCommands
	paramPool        sync.Pool // Per-call lazy parameter tables
	Stats            *Stats    // Parser statistics
}

// maxPooledParameters bounds the capacity kept in the parameter pool. A
// pathological packet can grow a buffer to maxParameters; dropping oversized
// buffers keeps every later parse from clearing a huge capacity.
const maxPooledParameters = 1024

// Pending reassembly retention is bounded in aggregate: each new entry
// allocates a totalLength-sized payload (up to the 10MiB per-message cap)
// held until completion or the TTL, so uncapped distinct sequence numbers
// would let a peer force unbounded retained memory with tiny fragments.
// The caps are generous for real captures, which keep only a handful of
// fragmented messages in flight.
const (
	maxPendingFragments     = 1024
	maxPendingFragmentBytes = 128 << 20 // aggregate admission cost over pending entries
)

// pendingCost is the retained memory one pending entry charges against
// maxPendingFragmentBytes: its payload plus its coverage bitset.
func pendingCost(totalLength int32) int64 {
	return int64(totalLength) + int64((totalLength+7)/8)
}

// subPendingCost releases one entry's admission charge and reports the
// clamped charge when the release underflows. Callers hold fragmentsMu
// and log the clamp after unlocking, so a debug-mode stdout stall cannot
// block every other fragment path. The clamp guards entries tests insert
// directly into the map, bypassing admission accounting; production
// charge/release paths are symmetric, so engaging the clamp signals an
// accounting asymmetry instead of silently over-admitting past the cap.
func (p *Parser) subPendingCost(totalLength int32) int64 {
	charge := pendingCost(totalLength)
	p.pendingBytes -= charge
	if p.pendingBytes < 0 {
		p.pendingBytes = 0
		return charge
	}
	return 0
}

// fragmentedPacket holds data for reassembling fragmented packets
type fragmentedPacket struct {
	totalLength  int32
	payload      []byte
	covered      []byte // bitset over payload offsets already copied in
	bytesWritten int
	createdAt    time.Time // When the fragment was first received
}

func newFragmentedPacket(totalLength int32) *fragmentedPacket {
	return &fragmentedPacket{
		totalLength: totalLength,
		payload:     make([]byte, totalLength),
		covered:     make([]byte, (int(totalLength)+7)/8),
		createdAt:   time.Now(),
	}
}

// addWritten records [start, end) in the coverage bitset and returns how
// many bytes were not already covered. Overlapping or duplicate fragments
// therefore cannot complete a message before every byte is present. Update
// cost is proportional to the fragment length, not to previously received
// ranges.
func (f *fragmentedPacket) addWritten(start, end int) int {
	newly := 0
	for i := start; i < end; i++ {
		mask := byte(1 << (uint(i) & 7))
		if f.covered[i>>3]&mask == 0 {
			f.covered[i>>3] |= mask
			newly++
		}
	}
	return newly
}

// NewParser creates a new Photon parser
func NewParser(handler PhotonHandler) *Parser {
	p := &Parser{
		handler:          handler,
		pendingFragments: make(map[int32]*fragmentedPacket),
		stopCleanup:      make(chan struct{}),
		recent:           newRecentCommands(),
		Stats:            NewStats(),
	}
	p.paramPool.New = func() any {
		params := make(Parameters, 0, 16)
		return &params
	}

	// Start background cleanup goroutine
	p.wg.Add(1)
	go p.cleanupLoop()

	return p
}

// SetDebug enables or disables debug output
func (p *Parser) SetDebug(debug bool) {
	p.debug.Store(debug)
}

// Close stops the cleanup goroutine and releases resources.
// Safe to call multiple times. Blocks until the cleanup goroutine has exited.
func (p *Parser) Close() {
	p.closeOnce.Do(func() {
		close(p.stopCleanup)
		p.wg.Wait()
	})
}

// cleanupLoop periodically removes expired fragments
func (p *Parser) cleanupLoop() {
	defer p.wg.Done()

	ticker := time.NewTicker(FragmentCleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			p.cleanupExpiredFragments()
		case <-p.stopCleanup:
			return
		}
	}
}

// cleanupExpiredFragments removes fragments older than FragmentTTL
func (p *Parser) cleanupExpiredFragments() {
	p.fragmentsMu.Lock()

	now := time.Now()
	expired := 0
	clampEntries := 0
	var clampCharge int64

	for seqNum, frag := range p.pendingFragments {
		if now.Sub(frag.createdAt) > FragmentTTL {
			delete(p.pendingFragments, seqNum)
			if charge := p.subPendingCost(frag.totalLength); charge != 0 {
				clampEntries++
				clampCharge += charge
			}
			expired++
			p.Stats.IncrFragmentsExpired()
		}
	}

	// Unlock before logging so a debug-mode stdout stall cannot block
	// every other fragment path behind fragmentsMu.
	p.fragmentsMu.Unlock()

	if p.debug.Load() {
		if clampEntries > 0 {
			fmt.Printf("  [Photon] Pending fragment bytes underflow clamped: entries=%d charge=%d\n",
				clampEntries, clampCharge)
		}
		if expired > 0 {
			fmt.Printf("  [Photon] Cleaned up %d expired fragments\n", expired)
		}
	}
}

// PendingFragmentsCount returns the number of pending fragments (for debugging/stats)
func (p *Parser) PendingFragmentsCount() int {
	p.fragmentsMu.RLock()
	defer p.fragmentsMu.RUnlock()
	return len(p.pendingFragments)
}

// ParsePacket parses a raw UDP payload as a Photon packet
func (p *Parser) ParsePacket(payload []byte) error {
	p.Stats.IncrPacketsReceived()
	p.Stats.AddBytesReceived(uint64(len(payload)))

	if len(payload) < PhotonHeaderLength {
		p.Stats.IncrPacketsMalformed()
		return fmt.Errorf("packet too short: %d bytes", len(payload))
	}

	r := NewBufferReader(payload)

	// Read Photon header
	_ = r.Skip(2) // peerId (ignored)

	flags, _ := r.ReadByte()
	commandCount, _ := r.ReadByte()

	_ = r.Skip(4) // timestamp (ignored)
	challenge, _ := r.ReadUint32()

	// Check flags
	isEncrypted := flags == 1
	isCrcEnabled := flags == 0xCC

	if isEncrypted {
		p.Stats.IncrPacketsEncrypted()
		if p.debug.Load() {
			fmt.Println("  [Photon] Skipping encrypted packet")
		}
		return nil
	}

	if isCrcEnabled {
		p.Stats.IncrPacketsWithCRC()
		// Skip CRC field and validate (for now, just skip)
		// In a full implementation, we'd validate the CRC
		_ = r.Skip(4)
		if p.debug.Load() {
			fmt.Println("  [Photon] Packet has CRC enabled (skipping validation)")
		}
	}

	// malformed tracks whether the command stream was truncated. A packet
	// with a valid Photon header but missing/incomplete commands is still
	// malformed: the counter choice must reflect that for accurate telemetry.
	// Any future break-point added to the command loop MUST set this flag.
	malformed := false

	// Process each command.
	// Note: !r.IsEmpty() is intentionally NOT in the loop condition. When
	// remaining bytes run out before commandCount is reached, the inner
	// `Remaining() < CommandHeaderLength` check catches it and sets the
	// malformed flag, so a truncated command stream is reported accurately
	// instead of silently counted as processed.
commandLoop:
	for i := 0; i < int(commandCount); i++ {
		if r.Remaining() < CommandHeaderLength {
			malformed = true
			if p.debug.Load() {
				fmt.Printf("  [Photon] Command header truncated: remaining=%d, need=%d\n",
					r.Remaining(), CommandHeaderLength)
			}
			break
		}

		commandType, _ := r.ReadByte()
		channel, _ := r.ReadByte()
		_ = r.Skip(1) // commandFlags (ignored)
		_ = r.Skip(1) // reserved

		commandLength, _ := r.ReadUint32()
		sequenceNumber, _ := r.ReadInt32()

		if commandLength < CommandHeaderLength {
			malformed = true
			if p.debug.Load() {
				fmt.Printf("  [Photon] Command length %d is smaller than header %d\n", commandLength, CommandHeaderLength)
			}
			break
		}
		dataLength := int(commandLength) - CommandHeaderLength

		if r.Remaining() < dataLength {
			malformed = true
			if p.debug.Load() {
				fmt.Printf("  [Photon] Command data truncated: remaining=%d, need=%d\n", r.Remaining(), dataLength)
			}
			break
		}

		switch commandType {
		case CommandTypeDisconnect:
			if p.debug.Load() {
				fmt.Println("  [Photon] Disconnect command")
			}
			// Disconnect is an intentional successful termination: count
			// it as processed before returning.
			p.Stats.IncrPacketsProcessed()
			return nil

		case CommandTypeSendUnreliable:
			// Four bytes of unreliable sequence precede the reliable body.
			if dataLength < 4 {
				malformed = true
				if p.debug.Load() {
					fmt.Printf("  [Photon] Unreliable command too short: data=%d\n", dataLength)
				}
				break commandLoop
			}
			_ = r.Skip(4)
			dataLength -= 4
			commandData, _ := r.ReadBytesNoCopy(dataLength)
			if !p.handleSendReliable(commandData) {
				malformed = true
				break commandLoop
			}

		case CommandTypeSendReliable:
			commandData, _ := r.ReadBytesNoCopy(dataLength)
			if p.recent.repeated(challenge, channel, commandType, sequenceNumber, commandData) {
				p.Stats.IncrCommandsRepeated()
				continue
			}
			if !p.handleSendReliable(commandData) {
				malformed = true
				break commandLoop
			}

		case CommandTypeSendFragment:
			commandData, _ := r.ReadBytesNoCopy(dataLength)
			if p.recent.repeated(challenge, channel, commandType, sequenceNumber, commandData) {
				p.Stats.IncrCommandsRepeated()
				continue
			}
			if !p.handleSendFragment(commandData, sequenceNumber) {
				malformed = true
				break commandLoop
			}

		default:
			_ = r.Skip(dataLength)
		}
	}

	if malformed {
		p.Stats.IncrPacketsMalformed()
	} else {
		p.Stats.IncrPacketsProcessed()
	}

	return nil
}

// handleSendReliable processes a reliable command payload. It returns false
// when the payload is malformed and should count as a malformed packet.
func (p *Parser) handleSendReliable(data []byte) bool {
	if len(data) < 2 {
		return false
	}

	r := NewBufferReader(data)

	// Reliable messages start with the 0xF3 signature. A different value is
	// an encrypted handshake or otherwise non-reliable payload; do not
	// interpret it as regular parameters. This check covers reliable,
	// unreliable and reassembled fragments because they all reach this entry.
	signature, _ := r.ReadByte()
	if signature != 0xF3 {
		p.Stats.IncrMessagesSignatureRejected()
		if p.debug.Load() {
			fmt.Printf("  [Photon] Skipping non-reliable signature 0x%02X\n", signature)
		}
		return true
	}

	messageType, _ := r.ReadByte()

	// Type 6 is Albion's internal request/key-exchange path. The app's
	// OnRequest is a no-op, so decoding it only adds work and noise.
	if messageType == MessageTypeInternalRequest {
		return true
	}

	// Get remaining data as a new BufferReader for decoding
	remaining := NewBufferReader(r.RemainingBytes())

	switch messageType {
	case MessageTypeOperationRequest:
		return p.decodeOperationRequest(remaining)

	case MessageTypeOperationResponse, MessageTypeInternalResponse:
		return p.decodeOperationResponse(remaining)

	case MessageTypeEventData:
		return p.decodeEventData(remaining)
	}
	return true
}

// handleSendFragment processes a fragmented packet. It returns false when the
// fragment is malformed and should count as a malformed packet.
func (p *Parser) handleSendFragment(data []byte, sequenceNumber int32) bool {
	if len(data) < FragmentHeaderLength {
		return false
	}

	p.Stats.IncrFragmentsReceived()

	r := NewBufferReader(data)

	startSequenceNumber, _ := r.ReadInt32()
	_ = r.Skip(4) // fragmentCount (ignored)
	_ = r.Skip(4) // fragmentNumber (ignored)
	totalLength, _ := r.ReadInt32()
	fragmentOffset, _ := r.ReadUint32()

	fragmentLength := len(data) - FragmentHeaderLength

	// Validate totalLength to prevent OOM from corrupted packets
	if totalLength <= 0 || totalLength > 10*1024*1024 {
		if p.debug.Load() {
			fmt.Printf("  [Photon] Fragment totalLength out of range: %d\n", totalLength)
		}
		return false
	}

	// Validate we have enough data
	if r.Remaining() < fragmentLength {
		if p.debug.Load() {
			fmt.Printf("  [Photon] Fragment data exceeds buffer: remaining=%d, fragLen=%d\n", r.Remaining(), fragmentLength)
		}
		return false
	}

	// Validate the fragment fits the destination before creating a pending
	// entry: a corrupt offset or length must count as malformed instead of
	// being kept until the TTL. A zero-length fragment contributes no bytes
	// and cannot complete a message.
	fragOff := int(fragmentOffset)
	if fragmentLength == 0 || fragmentOffset >= uint32(totalLength) || fragmentLength > int(totalLength)-fragOff {
		if p.debug.Load() {
			fmt.Printf("  [Photon] Fragment out of bounds: offset=%d length=%d total=%d\n",
				fragmentOffset, fragmentLength, totalLength)
		}
		return false
	}

	// Lock for concurrent access to pendingFragments
	p.fragmentsMu.Lock()

	// Get or create pending fragment
	frag, exists := p.pendingFragments[startSequenceNumber]
	if exists && frag.totalLength != totalLength {
		// All fragments of one message must agree on the total length; a
		// mismatch would index past the payload allocated by the first one.
		// Unlock before logging so a debug-mode stdout stall cannot block
		// every other fragment path behind fragmentsMu.
		existingTotal := frag.totalLength
		p.fragmentsMu.Unlock()
		if p.debug.Load() {
			fmt.Printf("  [Photon] Fragment totalLength mismatch: seq=%d existing=%d incoming=%d\n",
				startSequenceNumber, existingTotal, totalLength)
		}
		return false
	}
	if !exists {
		// Cap rejections unlock before logging, like the mismatch branch
		// above: a debug-mode stdout stall must not block fragment paths.
		if len(p.pendingFragments) >= maxPendingFragments {
			pending := len(p.pendingFragments)
			p.fragmentsMu.Unlock()
			if p.debug.Load() {
				fmt.Printf("  [Photon] Fragment pending cap reached: pending=%d limit=%d seq=%d\n",
					pending, maxPendingFragments, startSequenceNumber)
			}
			return false
		}
		if cost := pendingCost(totalLength); p.pendingBytes+cost > maxPendingFragmentBytes {
			pendingBytes := p.pendingBytes
			p.fragmentsMu.Unlock()
			if p.debug.Load() {
				fmt.Printf("  [Photon] Fragment pending bytes cap reached: pendingBytes=%d cost=%d limit=%d seq=%d\n",
					pendingBytes, cost, maxPendingFragmentBytes, startSequenceNumber)
			}
			return false
		}
		frag = newFragmentedPacket(totalLength)
		p.pendingFragments[startSequenceNumber] = frag
		p.pendingBytes += pendingCost(totalLength)
	}

	// Copy fragment data; the destination bounds were validated above.
	fragmentData, _ := r.ReadBytesNoCopy(fragmentLength)
	copy(frag.payload[fragOff:], fragmentData)
	frag.bytesWritten += frag.addWritten(fragOff, fragOff+fragmentLength)

	// Check if complete
	if frag.bytesWritten >= int(frag.totalLength) {
		delete(p.pendingFragments, startSequenceNumber)
		clampedCharge := p.subPendingCost(frag.totalLength)
		p.fragmentsMu.Unlock()

		p.Stats.IncrFragmentsCompleted()

		if p.debug.Load() {
			if clampedCharge != 0 {
				fmt.Printf("  [Photon] Pending fragment bytes underflow clamped: charge=%d totalLength=%d\n",
					clampedCharge, frag.totalLength)
			}
			fmt.Printf("  [Photon] Reassembled fragmented packet: %d bytes\n", frag.totalLength)
		}

		return p.handleSendReliable(frag.payload)
	}

	p.fragmentsMu.Unlock()
	return true
}

// decodeParameters scans the lazy parameter table into a per-call pooled
// buffer. The caller must pass the returned buffer to releaseParameters; each
// call gets its own buffer, so concurrent ParsePacket calls never share
// parameter storage. An error means the table is malformed and no handler
// should be invoked.
func (p *Parser) decodeParameters(r *BufferReader) (*Parameters, error) {
	buf := p.paramPool.Get().(*Parameters)
	parameters, err := scanParameters18(r, *buf)
	if err != nil {
		if parameters != nil {
			*buf = parameters
		}
		p.releaseParameters(buf)
		return nil, err
	}
	*buf = parameters
	return buf, nil
}

// releaseParameters clears a per-call buffer and returns it to the pool.
// Oversized buffers are dropped so a pathological packet cannot make every
// later parse clear a huge capacity.
func (p *Parser) releaseParameters(buf *Parameters) {
	if buf == nil {
		return
	}
	// Check the cap before clearing: an oversized buffer is dropped, so the
	// expensive clear would buy nothing. It is left to the GC.
	if cap(*buf) > maxPooledParameters {
		if p.debug.Load() {
			fmt.Printf("  [Photon] Dropping oversized pooled parameter buffer: cap=%d (limit %d)\n",
				cap(*buf), maxPooledParameters)
		}
		*buf = nil
		return
	}
	// Clear only the live entries: entries past len are unreachable through
	// the slice API and are overwritten by the next scan, so release costs
	// O(len) instead of O(cap) after one large packet grew the buffer.
	live := (*buf)[:len(*buf)]
	clear(live)
	*buf = live[:0]
	p.paramPool.Put(buf)
}

// decodeOperationRequest decodes an operation request
func (p *Parser) decodeOperationRequest(r *BufferReader) bool {
	if r.Remaining() < 1 {
		return false
	}

	operationCode, _ := r.ReadByte()
	parameters, err := p.decodeParameters(r)
	if err != nil {
		if p.debug.Load() {
			fmt.Printf("  [Photon] Skipping malformed request params (code=%d): %v\n", operationCode, err)
		}
		return false
	}
	defer p.releaseParameters(parameters)

	p.Stats.IncrRequestsDecoded()

	if p.debug.Load() {
		fmt.Printf("  [Photon] Request: code=%d, params=%d\n", operationCode, parameters.Len())
	}

	if p.handler != nil {
		p.handler.OnRequest(operationCode, parameters)
	}
	return true
}

// decodeOperationResponse decodes an operation response
func (p *Parser) decodeOperationResponse(r *BufferReader) bool {
	if r.Remaining() < 4 {
		return false
	}

	operationCode, _ := r.ReadByte()
	returnCode, _ := r.ReadInt16LE()

	// Read debug message: type byte + typed value (Protocol18 format)
	debugMessage := ""
	if !r.IsEmpty() {
		debugType, _ := r.ReadByte()
		debugVal := deserialize18(r, debugType)
		if s, ok := debugVal.(string); ok {
			debugMessage = s
		}
	}

	parameters, err := p.decodeParameters(r)
	if err != nil {
		if p.debug.Load() {
			fmt.Printf("  [Photon] Skipping malformed response params (code=%d): %v\n", operationCode, err)
		}
		return false
	}
	defer p.releaseParameters(parameters)

	p.Stats.IncrResponsesDecoded()

	if p.debug.Load() {
		fmt.Printf("  [Photon] Response: code=%d, return=%d, params=%d\n", operationCode, returnCode, parameters.Len())
	}

	if p.handler != nil {
		p.handler.OnResponse(operationCode, returnCode, debugMessage, parameters)
	}
	return true
}

// decodeEventData decodes an event
func (p *Parser) decodeEventData(r *BufferReader) bool {
	if r.Remaining() < 1 {
		return false
	}

	eventCode, _ := r.ReadByte()
	parameters, err := p.decodeParameters(r)
	if err != nil {
		if p.debug.Load() {
			fmt.Printf("  [Photon] Skipping malformed event params (code=%d): %v\n", eventCode, err)
		}
		return false
	}
	defer p.releaseParameters(parameters)

	p.Stats.IncrEventsDecoded()

	if p.debug.Load() {
		fmt.Printf("  [Photon] Event: code=%d, params=%d\n", eventCode, parameters.Len())
	}

	if p.handler != nil {
		p.handler.OnEvent(eventCode, parameters)
	}
	return true
}
