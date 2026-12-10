package photon

import "testing"

func BenchmarkParsePacketLazy200Params(b *testing.B) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := reliableEventPayload(200, 0xF3, MessageTypeEventData, 1)
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = parser.ParsePacket(packet)
	}
}

type decodeHandler struct{}

func (decodeHandler) OnRequest(byte, Params)                 {}
func (decodeHandler) OnResponse(byte, int16, string, Params) {}
func (decodeHandler) OnEvent(_ byte, params Params) {
	_, _ = params.GetAny(0)
	_, _ = params.GetAny(100)
	_, _ = params.GetAny(199)
}

func BenchmarkParsePacketLazyDecode(b *testing.B) {
	parser := NewParser(decodeHandler{})
	defer parser.Close()

	body := reliableEventPayload(200, 0xF3, MessageTypeEventData, 1)
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = parser.ParsePacket(packet)
	}
}
