package photon

import (
	"encoding/binary"
	"math"
	"reflect"
	"runtime/debug"
	"sort"
	"testing"
)

func float32LE(v float32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, math.Float32bits(v))
	return b
}

func TestParameterGetAnyScalars(t *testing.T) {
	tests := []struct {
		name string
		kind byte
		blob []byte
		want any
	}{
		{"int2", P18Int2, []byte{0x34, 0x12}, int32(0x1234)},
		{"string", P18String, []byte{0x02, 'o', 'k'}, "ok"},
		{"bool_true", P18BooleanTrue, nil, true},
		{"bool_false", P18BooleanFalse, nil, false},
		{"compressed_int", P18CompressedInt, []byte{0x02}, int32(1)},
		{"float", P18Float, float32LE(1.5), float32(1.5)},
		{"short_zero", P18ShortZero, nil, int16(0)},
		{"byte_zero", P18ByteZero, nil, byte(0)},
		{"int_zero", P18IntZero, nil, int32(0)},
		{"null", P18Null, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := (Parameter{Kind: tt.kind, Blob: tt.blob}).Value()
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Value() = %v (%T), want %v (%T)", got, got, tt.want, tt.want)
			}
		})
	}
}

func TestParameterGetAnyReusesExistingDecoder(t *testing.T) {
	// Protocol18 float array: count=2, then two little-endian float32s.
	blob := append([]byte{0x02}, float32LE(1)...)
	blob = append(blob, float32LE(2)...)

	got := (Parameter{Kind: P18FloatArray, Blob: blob}).Value()
	want := []float32{1, 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Value() = %v, want %v", got, want)
	}
}

func TestParameterGetAnyCustomSlim(t *testing.T) {
	// Slim type 133 (128 + 5), length=2, payload {0xAA, 0xBB}.
	got := (Parameter{Kind: 128 + 5, Blob: []byte{0x02, 0xAA, 0xBB}}).Value()
	want := map[string]interface{}{
		"customTypeCode": byte(5),
		"data":           []byte{0xAA, 0xBB},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Value() = %#v, want %#v", got, want)
	}
}

func TestParametersGetAny(t *testing.T) {
	params := Parameters{
		{ID: 2, Kind: P18String, Blob: []byte{0x02, 'o', 'k'}},
		{ID: 1, Kind: P18IntZero},
	}

	if got := params.Len(); got != 2 {
		t.Fatalf("Len() = %d, want 2", got)
	}

	got, ok := params.GetAny(2)
	if !ok || got != "ok" {
		t.Fatalf("GetAny(2) = %v, %v; want \"ok\", true", got, ok)
	}

	if _, ok := params.GetAny(99); ok {
		t.Fatal("GetAny(99) ok = true, want false")
	}

	keys := params.Keys()
	if !reflect.DeepEqual(keys, []byte{2, 1}) {
		t.Fatalf("Keys() = %v, want [2 1] in table order", keys)
	}
}

func TestParametersPreserveDuplicateKeys(t *testing.T) {
	params := make(Parameters, 300)
	for i := range params {
		params[i] = Parameter{ID: byte(i), Kind: P18IntZero}
	}
	if got := params.Len(); got != 300 {
		t.Fatalf("Len() = %d, want 300", got)
	}
	if got := len(params.Keys()); got != 300 {
		t.Fatalf("len(Keys()) = %d, want 300", got)
	}
}

func TestMapParamsGetAny(t *testing.T) {
	params := MapParams{
		1: int32(100),
		2: "test",
		3: true,
		4: int64(999),
		5: byte(41),
		6: float32(1.5),
	}
	if got := params.Len(); got != 6 {
		t.Fatalf("Len() = %d, want 6", got)
	}
	tests := []struct {
		key  byte
		want any
	}{
		{1, int32(100)},
		{2, "test"},
		{3, true},
		{4, int64(999)},
		{5, byte(41)},
		{6, float32(1.5)},
	}
	for _, tt := range tests {
		got, ok := params.GetAny(tt.key)
		if !ok {
			t.Fatalf("GetAny(%d) ok = false, want true", tt.key)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("GetAny(%d) = %v (%T), want %v (%T)", tt.key, got, got, tt.want, tt.want)
		}
	}
	if _, ok := params.GetAny(99); ok {
		t.Fatal("GetAny(99) ok = true, want false")
	}
	presentNil := MapParams{7: nil}
	if got, ok := presentNil.GetAny(7); !ok || got != nil {
		t.Fatalf("MapParams{7:nil}.GetAny(7) = %v, %v; want nil, true (present-null distinct from missing)", got, ok)
	}
	if _, ok := presentNil.GetAny(99); ok {
		t.Fatal("MapParams{7:nil}.GetAny(99) ok = true, want false")
	}
	keys := params.Keys()
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	if !reflect.DeepEqual(keys, []byte{1, 2, 3, 4, 5, 6}) {
		t.Fatalf("Keys() = %v, want [1 2 3 4 5 6]", keys)
	}
}

func TestParseEventAllocationBudget(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// 200 zero-valued parameters: the eager decoder allocated a map entry and
	// an interface value for every one of them. The lazy path only scans them.
	body := reliableEventPayload(200, 0xF3, MessageTypeEventData, 1)
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("warmup ParsePacket: %v", err)
	}
	if handler.events != 1 || handler.lastEventParams != 200 {
		t.Fatalf("warmup did not deliver 200 params: events=%d params=%d",
			handler.events, handler.lastEventParams)
	}

	// Prevent an automatic GC from evicting the warmed pool between runs;
	// this test asserts the hot path, not GC behaviour.
	oldGC := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(oldGC)

	eventsBefore := handler.events
	allocs := testing.AllocsPerRun(100, func() {
		if err := parser.ParsePacket(packet); err != nil {
			t.Errorf("measured ParsePacket: %v", err)
		}
	})
	if delta := handler.events - eventsBefore; delta < 100 {
		t.Fatalf("measured runs delivered %d events, want at least 100 (decode must run)", delta)
	}
	if allocs > 0 {
		t.Fatalf("ParsePacket allocations = %.1f, want 0 after warmup", allocs)
	}
}

// captureParamsHandler records the Params slice passed to OnEvent so the test
// can inspect the backing entries after the parser releases the buffer.
type captureParamsHandler struct {
	params  Params
	length  int
	hadBlob bool
}

func (h *captureParamsHandler) OnRequest(byte, Params)                 {}
func (h *captureParamsHandler) OnResponse(byte, int16, string, Params) {}
func (h *captureParamsHandler) OnEvent(_ byte, params Params) {
	h.params = params
	h.length = params.Len()
	if ps, ok := params.(*Parameters); ok && len(*ps) > 0 {
		h.hadBlob = (*ps)[0].Blob != nil
	}
}

func TestParameterBufferReuseClearsBlobs(t *testing.T) {
	handler := &captureParamsHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// The event carries three parameters, so the handler receives Blob
	// views into the packet for the string entries.
	body := []byte{0xF3, MessageTypeEventData, 1}
	body = appendVarint(body, 3)
	body = append(body, 1, P18String, 2, 'o', 'k')
	body = append(body, 2, P18IntZero)
	body = append(body, 3, P18String, 2, 'o', 'k')
	if err := parser.ParsePacket(buildCommandPacket(CommandTypeSendReliable, nil, body)); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}

	if handler.length != 3 || !handler.hadBlob {
		t.Fatalf("handler did not receive the populated parameters: len=%d hadBlob=%v", handler.length, handler.hadBlob)
	}

	params, ok := handler.params.(*Parameters)
	if !ok {
		t.Fatalf("handler params type = %T, want *Parameters", handler.params)
	}

	// releaseParameters runs before ParsePacket returns and resets the
	// slice, so inspect the backing array and require every live entry's
	// old Blob (and ID/Kind) to be cleared.
	live := (*params)[:3]
	for i := range live {
		if live[i].Blob != nil || live[i].ID != 0 || live[i].Kind != 0 {
			t.Fatalf("released live entry %d = %+v, want zeroed", i, live[i])
		}
	}
}

func TestParametersGetAnyLastDuplicate(t *testing.T) {
	params := Parameters{
		{ID: 1, Kind: P18String, Blob: []byte{1, 'a'}},
		{ID: 1, Kind: P18String, Blob: []byte{1, 'b'}},
	}
	got, ok := params.GetAny(1)
	if !ok || got != "b" {
		t.Fatalf("GetAny(1) = %v, %v; want \"b\", true (last match)", got, ok)
	}
}

func TestParametersGetAnyPresentNull(t *testing.T) {
	params := Parameters{{ID: 3, Kind: P18Null}}

	got, ok := params.GetAny(3)
	if !ok || got != nil {
		t.Fatalf("GetAny(3) = %v, %v; want nil, true", got, ok)
	}
	if _, ok := params.GetAny(99); ok {
		t.Fatal("GetAny(99) ok = true, want false for missing key")
	}
}

func TestParametersLenKeysUseLengthNotCapacity(t *testing.T) {
	params := make(Parameters, 1, 4)
	params[0] = Parameter{ID: 7, Kind: P18IntZero}

	if got := params.Len(); got != 1 {
		t.Fatalf("Len() = %d, want 1 (cap is %d)", got, cap(params))
	}
	if keys := params.Keys(); !reflect.DeepEqual(keys, []byte{7}) {
		t.Fatalf("Keys() = %v, want [7]", keys)
	}
	got, ok := params.GetAny(7)
	if !ok || got != int32(0) {
		t.Fatalf("GetAny(7) = %v, %v; want 0, true", got, ok)
	}
	// Zero-value tail entries beyond len (ID 0) must not be found.
	if got, ok := params.GetAny(0); ok || got != nil {
		t.Fatalf("GetAny(0) = %v, %v; want nil, false for tail beyond len", got, ok)
	}
}
