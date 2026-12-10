package photon

import "testing"

func BenchmarkParsePacketLazy200Params(b *testing.B) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := reliableEventPayload(200, 0xF3, MessageTypeEventData, 1)
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	if err := parser.ParsePacket(packet); err != nil || handler.events != 1 || handler.lastEventParams != 200 {
		b.Fatalf("warmup parse: err=%v events=%d params=%d, want nil/1/200", err, handler.events, handler.lastEventParams)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = parser.ParsePacket(packet)
	}
}

type decodeHandler struct {
	events int
	oks    int
}

func (*decodeHandler) OnRequest(byte, Params)                 {}
func (*decodeHandler) OnResponse(byte, int16, string, Params) {}
func (h *decodeHandler) OnEvent(_ byte, params Params) {
	h.events++
	for _, k := range []byte{0, 100, 199} {
		if _, ok := params.GetAny(k); ok {
			h.oks++
		}
	}
}

func BenchmarkParsePacketLazyDecode(b *testing.B) {
	handler := &decodeHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := reliableEventPayload(200, 0xF3, MessageTypeEventData, 1)
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	if err := parser.ParsePacket(packet); err != nil || handler.events != 1 || handler.oks != 3 {
		b.Fatalf("warmup parse: err=%v events=%d oks=%d, want nil/1/3", err, handler.events, handler.oks)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = parser.ParsePacket(packet)
	}
}

// BenchmarkParsePacketLazyMixedParams exercises sized (string) alongside
// fixed-width (int16) parameters through the scan and selective decode
// paths, complementing the zero-width IntZero payloads above.
func BenchmarkParsePacketLazyMixedParams(b *testing.B) {
	handler := &decodeHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := []byte{0xF3, MessageTypeEventData, 1}
	body = appendVarint(body, 200)
	for i := 0; i < 200; i++ {
		if i%2 == 0 {
			body = append(body, byte(i), P18String, 5, 'h', 'e', 'l', 'l', 'o')
		} else {
			body = append(body, byte(i), P18Short, 0x34, 0x12)
		}
	}
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	if err := parser.ParsePacket(packet); err != nil || handler.events != 1 || handler.oks != 3 {
		b.Fatalf("warmup parse: err=%v events=%d oks=%d, want nil/1/3", err, handler.events, handler.oks)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = parser.ParsePacket(packet)
	}
}
