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

	allocs := testing.AllocsPerRun(100, func() {
		_ = parser.ParsePacket(packet)
	})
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

	// The event carries a string parameter, so the handler receives a Blob
	// view into the packet.
	body := []byte{0xF3, MessageTypeEventData, 1}
	body = appendVarint(body, 1)
	body = append(body, 1, P18String, 2, 'o', 'k')
	if err := parser.ParsePacket(buildCommandPacket(CommandTypeSendReliable, nil, body)); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}

	if handler.length != 1 || !handler.hadBlob {
		t.Fatalf("handler did not receive the populated parameter: len=%d hadBlob=%v", handler.length, handler.hadBlob)
	}

	params, ok := handler.params.(*Parameters)
	if !ok {
		t.Fatalf("handler params type = %T, want *Parameters", handler.params)
	}

	// releaseParameters runs before ParsePacket returns and resets the slice,
	// so inspect the backing array and require the old Blob to be cleared.
	full := (*params)[:cap(*params)]
	if len(full) == 0 || full[0].Blob != nil {
		t.Fatalf("released buffer still references the previous payload")
	}
}

// TestReleaseParametersClearsWholeCapacity verifies that release clears every
// entry through cap, not only the entries in the current length. A stale Blob
// in the unused tail would otherwise alias a previous packet.
func TestReleaseParametersClearsWholeCapacity(t *testing.T) {
	parser := NewParser(&captureParamsHandler{})
	defer parser.Close()

	buf := make(Parameters, 1, maxPooledParameters)
	full := buf[:cap(buf)]
	for i := range full {
		full[i].Blob = []byte{0x09}
	}

	parser.releaseParameters(&buf)
	if buf == nil {
		t.Fatal("buffer at the retention limit was dropped")
	}

	full = buf[:cap(buf)]
	for i := range full {
		if full[i].Blob != nil {
			t.Fatalf("entry %d Blob not cleared after release", i)
		}
	}
}

// TestParameterValueUnhashableDictKey verifies that a dictionary whose key
// type decodes to an unhashable value ([]byte) does not panic in Value():
// the entry is skipped instead of crashing the capture goroutine.
func TestParameterValueUnhashableDictKey(t *testing.T) {
	// Dictionary: keyType=ByteArray, valueType=Byte, count=1,
	// key = len 2 {0xAA,0xBB}, value = 0x42.
	blob := []byte{P18ByteArray, P18Byte, 0x01, 0x02, 0xAA, 0xBB, 0x42}
	got := (Parameter{Kind: P18Dictionary, Blob: blob}).Value()
	m, ok := got.(map[interface{}]interface{})
	if !ok {
		t.Fatalf("Value() = %#v (%T), want empty dict map", got, got)
	}
	if len(m) != 0 {
		t.Fatalf("Value() = %v, want unhashable-key entry skipped (empty map)", m)
	}
}

// TestParameterValueUnhashableHashtableKey verifies the same guard on the
// hashtable decode path, where the key type is inline per entry.
func TestParameterValueUnhashableHashtableKey(t *testing.T) {
	// Hashtable: count=1, keyType=ByteArray, key = len 1 {0xAA},
	// valueType=Byte, value = 0x42.
	blob := []byte{0x01, P18ByteArray, 0x01, 0xAA, P18Byte, 0x42}
	got := (Parameter{Kind: P18Hashtable, Blob: blob}).Value()
	m, ok := got.(map[interface{}]interface{})
	if !ok {
		t.Fatalf("Value() = %#v (%T), want empty hashtable map", got, got)
	}
	if len(m) != 0 {
		t.Fatalf("Value() = %v, want unhashable-key entry skipped (empty map)", m)
	}
}

// TestParametersLenKeysUseLengthNotCapacity verifies that Len/Keys/GetAny
// observe the slice length, not the pooled capacity retained after a larger
// earlier packet shrinks the table.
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
}

// TestParametersGetAnyPresentNull verifies that a present parameter decoding
// to nil reports ok=true, distinguishing it from a missing key.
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

// TestParameterValueUnhashableKeySkipsAndContinues verifies that an
// unhashable entry is skipped without losing later hashable entries in the
// same collection (dictionary Unknown inline types and hashtable).
func TestParameterValueUnhashableKeySkipsAndContinues(t *testing.T) {
	t.Run("dictionary_unknown_inline", func(t *testing.T) {
		// keyType/valueType both Unknown (inline per entry), count=2.
		// Entry 1: ByteArray key (unhashable) -> skipped.
		// Entry 2: Byte key 0x07 -> Byte value 0x09 -> kept.
		blob := []byte{P18Unknown, P18Unknown, 0x02,
			P18ByteArray, 0x01, 0xAA, P18Byte, 0x01,
			P18Byte, 0x07, P18Byte, 0x09}
		got := (Parameter{Kind: P18Dictionary, Blob: blob}).Value()
		m, ok := got.(map[interface{}]interface{})
		if !ok || len(m) != 1 || m[byte(0x07)] != byte(0x09) {
			t.Fatalf("Value() = %#v, want map[7:9] with unhashable entry skipped", got)
		}
	})

	t.Run("hashtable", func(t *testing.T) {
		// count=2; entry 1 ByteArray key -> skipped; entry 2 Byte key kept.
		blob := []byte{0x02,
			P18ByteArray, 0x01, 0xAA, P18Byte, 0x01,
			P18Byte, 0x07, P18Byte, 0x09}
		got := (Parameter{Kind: P18Hashtable, Blob: blob}).Value()
		m, ok := got.(map[interface{}]interface{})
		if !ok || len(m) != 1 || m[byte(0x07)] != byte(0x09) {
			t.Fatalf("Value() = %#v, want map[7:9] with unhashable entry skipped", got)
		}
	})
}

// TestParameterValueNullDictKey verifies that a present-but-null key is
// skipped without panicking (the nil conjunct guards reflect on nil).
func TestParameterValueNullDictKey(t *testing.T) {
	t.Run("dictionary", func(t *testing.T) {
		// keyType=Null, valueType=Byte, count=1; the null key consumes no
		// bytes and the byte value keeps the entry non-zero-width.
		blob := []byte{P18Null, P18Byte, 0x01, 0x42}
		got := (Parameter{Kind: P18Dictionary, Blob: blob}).Value()
		m, ok := got.(map[interface{}]interface{})
		if !ok || len(m) != 0 {
			t.Fatalf("Value() = %#v, want empty map (null key skipped)", got)
		}
	})

	t.Run("hashtable", func(t *testing.T) {
		blob := []byte{0x01, P18Null, P18Byte, 0x42}
		got := (Parameter{Kind: P18Hashtable, Blob: blob}).Value()
		m, ok := got.(map[interface{}]interface{})
		if !ok || len(m) != 0 {
			t.Fatalf("Value() = %#v, want empty map (null key skipped)", got)
		}
	})
}

// TestParameterValueUnhashableArrayWrappers verifies the unhashable-key
// skip on the DictionaryArray/HashtableArray decode surfaces (which share
// the dictionary/hashtable entry decoders).
func TestParameterValueUnhashableArrayWrappers(t *testing.T) {
	t.Run("dictionary_array", func(t *testing.T) {
		// keyType=ByteArray, valueType=Byte, one dict, one entry.
		blob := []byte{P18ByteArray, P18Byte, 0x01, 0x01, 0x01, 0xAA, 0x42}
		got := (Parameter{Kind: P18DictionaryArray, Blob: blob}).Value()
		arr, ok := got.([]map[interface{}]interface{})
		if !ok || len(arr) != 1 || len(arr[0]) != 0 {
			t.Fatalf("Value() = %#v, want one empty dict (unhashable entry skipped)", got)
		}
	})

	t.Run("hashtable_array", func(t *testing.T) {
		// count=1 outer, entry count=1, ByteArray key, Byte value.
		blob := []byte{0x01, 0x01, P18ByteArray, 0x01, 0xAA, P18Byte, 0x42}
		got := (Parameter{Kind: P18HashtableArray, Blob: blob}).Value()
		arr, ok := got.([]map[interface{}]interface{})
		if !ok || len(arr) != 1 || len(arr[0]) != 0 {
			t.Fatalf("Value() = %#v, want one empty map (unhashable entry skipped)", got)
		}
	})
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
