package photon

import (
	"encoding/binary"
	"math"
	"reflect"
	"runtime"
	"runtime/debug"
	"sort"
	"testing"
	"time"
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

// budgetHandler calls GetAny on the first and last IntZero entries during
// OnEvent, so the allocation budget also covers the lookup path: decoding
// every entry into a map to answer one lookup would allocate per run.
type budgetHandler struct {
	events     int
	lastParams int
	getAnyOK   int
}

func (h *budgetHandler) OnRequest(byte, Params)                 {}
func (h *budgetHandler) OnResponse(byte, int16, string, Params) {}
func (h *budgetHandler) OnEvent(_ byte, params Params) {
	h.events++
	h.lastParams = params.Len()
	if _, ok := params.GetAny(0); ok {
		h.getAnyOK++
	}
	if _, ok := params.GetAny(199); ok {
		h.getAnyOK++
	}
}

func TestParseEventAllocationBudget(t *testing.T) {
	handler := &budgetHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// 200 zero-valued parameters: the eager decoder allocated a map entry and
	// an interface value for every one of them. The lazy path only scans them.
	body := reliableEventPayload(200, 0xF3, MessageTypeEventData, 1)
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	if err := parser.ParsePacket(packet); err != nil {
		t.Fatalf("warmup ParsePacket: %v", err)
	}
	if handler.events != 1 || handler.lastParams != 200 || handler.getAnyOK != 2 {
		t.Fatalf("warmup did not deliver 200 params with GetAny hits: events=%d params=%d getAnyOK=%d",
			handler.events, handler.lastParams, handler.getAnyOK)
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
	if allocs > float64(budgetAllocsLimit(0)) {
		t.Fatalf("ParsePacket allocations = %.1f, want at most %d after warmup", allocs, budgetAllocsLimit(0))
	}
}

// TestParseEventAllocationBudgetSizedBlobs pins the zero-allocation scan path
// for sized (string) parameters too: copying blobs in Slice or eagerly
// decoding sized kinds would allocate per parameter even when the handler
// only calls Len(). The measured loop also parses request and response
// packets, so losing the pooled buffer release on those paths allocates.
func TestParseEventAllocationBudgetSizedBlobs(t *testing.T) {
	handler := &mockHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := []byte{0xF3, MessageTypeEventData, 1}
	body = appendVarint(body, 200)
	for i := 0; i < 200; i++ {
		body = append(body, byte(i), P18String, 1, 'x')
	}
	packet := buildCommandPacket(CommandTypeSendReliable, nil, body)

	reqBody := []byte{0xF3, MessageTypeOperationRequest, 7}
	reqBody = appendVarint(reqBody, 1)
	reqBody = append(reqBody, 1, P18String, 1, 'x')
	reqPacket := buildCommandPacket(CommandTypeSendReliable, nil, reqBody)

	respBody := []byte{0xF3, MessageTypeOperationResponse, 7, 0, 0, P18String, 0x02, 'o', 'k'}
	respBody = appendVarint(respBody, 1)
	respBody = append(respBody, 1, P18String, 1, 'x')
	respPacket := buildCommandPacket(CommandTypeSendReliable, nil, respBody)

	for _, p := range [][]byte{packet, reqPacket, respPacket} {
		if err := parser.ParsePacket(p); err != nil {
			t.Fatalf("warmup ParsePacket: %v", err)
		}
	}
	if handler.events != 1 || handler.requests != 1 || handler.responses != 1 || handler.lastEventParams != 200 {
		t.Fatalf("warmup did not deliver event/request/response: events=%d requests=%d responses=%d params=%d",
			handler.events, handler.requests, handler.responses, handler.lastEventParams)
	}

	oldGC := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(oldGC)

	eventsBefore := handler.events
	requestsBefore := handler.requests
	responsesBefore := handler.responses
	allocs := testing.AllocsPerRun(100, func() {
		for _, p := range [][]byte{packet, reqPacket, respPacket} {
			if err := parser.ParsePacket(p); err != nil {
				t.Errorf("measured ParsePacket: %v", err)
			}
		}
	})
	if delta := handler.events - eventsBefore; delta < 100 {
		t.Fatalf("measured runs delivered %d events, want at least 100 (decode must run)", delta)
	}
	if delta := handler.requests - requestsBefore; delta < 100 {
		t.Fatalf("measured runs delivered %d requests, want at least 100 (decode must run)", delta)
	}
	if delta := handler.responses - responsesBefore; delta < 100 {
		t.Fatalf("measured runs delivered %d responses, want at least 100 (decode must run)", delta)
	}
	// At most two allocations per run: the response path decodes its
	// non-empty debug string once (byte copy + string conversion). Blob
	// copying or a lost pooled release would allocate per
	// parameter/packet and exceed this.
	if allocs > float64(budgetAllocsLimit(2)) {
		t.Fatalf("ParsePacket allocations = %.1f, want at most %d (debug-string decode) for sized blobs after warmup", allocs, budgetAllocsLimit(2))
	}
}

// captureParamsHandler records the Params slice passed to OnEvent so the test
// can inspect the backing entries after the parser releases the buffer.
type captureParamsHandler struct {
	params      Params
	length      int
	hadBlob     bool
	req         Params
	reqLen      int
	reqHadBlob  bool
	resp        Params
	respLen     int
	respHadBlob bool
}

func (h *captureParamsHandler) OnRequest(_ byte, params Params) {
	h.req = params
	h.reqLen = params.Len()
	if ps, ok := params.(*Parameters); ok && len(*ps) > 0 {
		h.reqHadBlob = (*ps)[0].Blob != nil
	}
}
func (h *captureParamsHandler) OnResponse(_ byte, _ int16, _ string, params Params) {
	h.resp = params
	h.respLen = params.Len()
	if ps, ok := params.(*Parameters); ok && len(*ps) > 0 {
		h.respHadBlob = (*ps)[0].Blob != nil
	}
}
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

// TestParameterBufferReuseClearsBlobsOnRequest pins the request-path
// release: deleting the deferred release in decodeOperationRequest must
// leave the retained Params blobs populated after ParsePacket returns.
func TestParameterBufferReuseClearsBlobsOnRequest(t *testing.T) {
	handler := &captureParamsHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	body := []byte{0xF3, MessageTypeOperationRequest, 99}
	body = appendVarint(body, 1)
	body = append(body, 1, P18String, 2, 'o', 'k')
	if err := parser.ParsePacket(buildCommandPacket(CommandTypeSendReliable, nil, body)); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.reqLen != 1 || !handler.reqHadBlob {
		t.Fatalf("during OnRequest: len=%d hadBlob=%v, want 1/true (release must run after the handler)", handler.reqLen, handler.reqHadBlob)
	}
	params, ok := handler.req.(*Parameters)
	if !ok || params.Len() != 0 {
		t.Fatalf("retained request params = %#v, want cleared after release", handler.req)
	}
	full := (*params)[:cap(*params)]
	if len(full) == 0 || full[0].Blob != nil {
		t.Fatalf("released request buffer still references the previous payload")
	}
}

// TestParameterBufferReuseClearsBlobsOnResponse pins the response-path
// release the same way for decodeOperationResponse.
func TestParameterBufferReuseClearsBlobsOnResponse(t *testing.T) {
	handler := &captureParamsHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	// Op code 7, return code 0, non-empty debug string "ok"
	// (type + length-prefixed bytes), then one string parameter.
	body := []byte{0xF3, MessageTypeOperationResponse, 7, 0, 0, P18String, 0x02, 'o', 'k'}
	body = appendVarint(body, 1)
	body = append(body, 1, P18String, 2, 'o', 'k')
	if err := parser.ParsePacket(buildCommandPacket(CommandTypeSendReliable, nil, body)); err != nil {
		t.Fatalf("ParsePacket: %v", err)
	}
	if handler.respLen != 1 || !handler.respHadBlob {
		t.Fatalf("during OnResponse: len=%d hadBlob=%v, want 1/true (release must run after the handler)", handler.respLen, handler.respHadBlob)
	}
	params, ok := handler.resp.(*Parameters)
	if !ok || params.Len() != 0 {
		t.Fatalf("retained response params = %#v, want cleared after release", handler.resp)
	}
	full := (*params)[:cap(*params)]
	if len(full) == 0 || full[0].Blob != nil {
		t.Fatalf("released response buffer still references the previous payload")
	}
}

// TestReleaseParametersClearsLiveEntriesAtCapacityLimit verifies that
// release clears the live entries (through len) before truncating to zero
// length. Entries past len are unreachable through the slice API and are
// overwritten by the next scan, so clearing costs O(len) instead of
// O(cap); the live range must not retain Blob references into the
// previous packet.
func TestReleaseParametersClearsLiveEntriesAtCapacityLimit(t *testing.T) {
	parser := NewParser(&captureParamsHandler{})
	defer parser.Close()

	buf := make(Parameters, 3, maxPooledParameters)
	for i := range buf {
		buf[i].Blob = []byte{0x09}
	}

	parser.releaseParameters(&buf)
	if buf == nil {
		t.Fatal("buffer at the retention limit was dropped")
	}
	if len(buf) != 0 {
		t.Fatalf("released buffer len = %d, want 0", len(buf))
	}

	full := buf[:3]
	for i := range full {
		if full[i].Blob != nil {
			t.Fatalf("live entry %d Blob not cleared after release", i)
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
	// Zero-value tail entries beyond len (ID 0) must not be found.
	if got, ok := params.GetAny(0); ok || got != nil {
		t.Fatalf("GetAny(0) = %v, %v; want nil, false for tail beyond len", got, ok)
	}

	// A live entry with ID 0 must be found: key 0 is a real parameter ID
	// (handlers read the cluster string from param 0), not a sentinel.
	live := make(Parameters, 1, 4)
	live[0] = Parameter{ID: 0, Kind: P18String, Blob: []byte{0x01, 'x'}}
	if got, ok := live.GetAny(0); !ok || got != "x" {
		t.Fatalf("GetAny(0) = %v, %v; want \"x\", true for live ID-0 entry", got, ok)
	}
	if keys := live.Keys(); !reflect.DeepEqual(keys, []byte{0}) {
		t.Fatalf("Keys() = %v, want [0]", keys)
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

// TestParameterValueDeepNestingBounded verifies that decoding a deeply
// nested value directly (bypassing the scanner) returns nil at the depth
// bound instead of recursing until the goroutine stack overflows.
func TestParameterValueDeepNestingBounded(t *testing.T) {
	buildObjectArrayChain := func(levels int) []byte {
		blob := []byte{}
		for i := 0; i < levels; i++ {
			blob = append(blob, 0x01, P18ObjectArray)
		}
		return append(blob, 0x01, P18Byte, 0x42)
	}
	buildHashtableChain := func(levels int) []byte {
		blob := []byte{}
		for i := 0; i < levels; i++ {
			blob = append(blob, 0x01, P18Byte, 0x01, P18Hashtable)
		}
		return append(blob, 0x01, P18Byte, 0x01, P18Byte, 0x42)
	}

	// At the bound the innermost elements decode to nil instead of the
	// chain continuing to its leaf: descent stops near maxScanDepth.
	oaDepth := func(v interface{}) int {
		depth := 0
		for {
			arr, ok := v.([]interface{})
			if !ok || len(arr) == 0 {
				return depth
			}
			v = arr[0]
			depth++
		}
	}
	if d := oaDepth((Parameter{Kind: P18ObjectArray, Blob: buildObjectArrayChain(200)}).Value()); d > 129 {
		t.Fatalf("200-deep ObjectArray decoded %d levels, want bounded at %d", d, maxScanDepth)
	}
	if d := oaDepth((Parameter{Kind: P18ObjectArray, Blob: buildObjectArrayChain(32)}).Value()); d != 33 {
		t.Fatalf("32-deep ObjectArray decoded %d levels, want 33 (32 + leaf array)", d)
	}

	htDepth := func(v interface{}) int {
		depth := 0
		for {
			m, ok := v.(map[interface{}]interface{})
			if !ok {
				return depth
			}
			next, present := m[byte(0x01)]
			if !present {
				return depth
			}
			v = next
			depth++
		}
	}
	if d := htDepth((Parameter{Kind: P18Hashtable, Blob: buildHashtableChain(200)}).Value()); d > 129 {
		t.Fatalf("200-deep Hashtable decoded %d levels, want bounded at %d", d, maxScanDepth)
	}
	if d := htDepth((Parameter{Kind: P18Hashtable, Blob: buildHashtableChain(32)}).Value()); d != 33 {
		t.Fatalf("32-deep Hashtable decoded %d levels, want 33 (32 + leaf table)", d)
	}

	// Exact ObjectArray boundary: 127 levels reach the leaf byte, 128 stop
	// one level earlier with a nil leaf.
	leaf := func(v interface{}) interface{} {
		for {
			arr, ok := v.([]interface{})
			if !ok || len(arr) == 0 {
				return v
			}
			v = arr[0]
		}
	}
	if got := leaf((Parameter{Kind: P18ObjectArray, Blob: buildObjectArrayChain(127)}).Value()); got != byte(0x42) {
		t.Fatalf("127-deep ObjectArray leaf = %#v, want byte(0x42)", got)
	}
	if got := leaf((Parameter{Kind: P18ObjectArray, Blob: buildObjectArrayChain(128)}).Value()); got != nil {
		t.Fatalf("128-deep ObjectArray leaf = %#v, want nil at depth bound", got)
	}

	// Dictionary value chain (typed and Unknown-inline) mirrors the scanner.
	buildDictChain := func(levels int) []byte {
		blob := []byte{P18Byte, P18Dictionary, 0x01, 0x01}
		for i := 0; i < levels; i++ {
			blob = append(blob, P18Byte, P18Dictionary, 0x01, 0x01)
		}
		return append(blob, P18Byte, P18Byte, 0x01, 0x01, 0x42)
	}
	buildUnknownDictChain := func(levels int) []byte {
		blob := []byte{P18Byte, P18Unknown, 0x01, 0x01}
		for i := 0; i < levels; i++ {
			blob = append(blob, P18Dictionary, P18Byte, P18Unknown, 0x01, 0x01)
		}
		return append(blob, P18Byte, 0x42)
	}
	for _, tc := range []struct {
		name string
		blob []byte
	}{
		{name: "dictionary_value", blob: buildDictChain(200)},
		{name: "dictionary_unknown_value", blob: buildUnknownDictChain(200)},
	} {
		if d := htDepth((Parameter{Kind: P18Dictionary, Blob: tc.blob}).Value()); d > 129 {
			t.Fatalf("200-deep %s decoded %d levels, want bounded at %d", tc.name, d, maxScanDepth)
		}
	}
	if d := htDepth((Parameter{Kind: P18Dictionary, Blob: buildDictChain(32)}).Value()); d != 34 {
		t.Fatalf("32-deep Dictionary decoded %d levels, want 34 (32 + outer + leaf)", d)
	}

	// Array-wrapper chains gain depth at both the wrapper and inner hops:
	// 100 levels cross the bound, dropping either increment lands within it.
	buildDictArrayChain := func(levels int) []byte {
		blob := []byte{P18Byte, P18DictionaryArray, 0x01, 0x01, 0x01}
		for i := 0; i < levels; i++ {
			blob = append(blob, P18Byte, P18DictionaryArray, 0x01, 0x01, 0x01)
		}
		return append(blob, P18Byte, P18Byte, 0x01, 0x01, 0x01, 0x42)
	}
	buildHashtableArrayChain := func(levels int) []byte {
		blob := []byte{0x01, 0x01, P18Byte, 0x01, P18HashtableArray}
		for i := 0; i < levels; i++ {
			blob = append(blob, 0x01, 0x01, P18Byte, 0x01, P18HashtableArray)
		}
		return append(blob, 0x01, 0x01, P18Byte, 0x01, P18Byte, 0x42)
	}
	arrayDepth := func(v interface{}) int {
		depth := 0
		for {
			arr, ok := v.([]map[interface{}]interface{})
			if !ok || len(arr) == 0 {
				return depth
			}
			next, present := arr[0][byte(0x01)]
			if !present {
				return depth
			}
			v = next
			depth++
		}
	}
	for _, tc := range []struct {
		name string
		kind byte
		blob []byte
	}{
		{name: "dictionary_array", kind: P18DictionaryArray, blob: buildDictArrayChain(100)},
		{name: "hashtable_array", kind: P18HashtableArray, blob: buildHashtableArrayChain(100)},
	} {
		if d := arrayDepth((Parameter{Kind: tc.kind, Blob: tc.blob}).Value()); d > 70 {
			t.Fatalf("100-deep %s decoded %d levels, want bounded near %d (both hops increment)", tc.name, d, maxScanDepth/2)
		}
	}

	// Key-nested chains: the nested key decodes to a map (or nil at the
	// bound), so the entry is skipped either way; assert the skip outcome
	// and that decode terminates instead of recursing unbounded.
	buildDictKeyChain := func(levels int) []byte {
		blob := []byte{P18Dictionary, P18Byte, 0x01}
		for i := 0; i < levels; i++ {
			blob = append(blob, P18Dictionary, P18Byte, 0x01)
		}
		blob = append(blob, P18Byte, P18Byte, 0x01, 0x01, 0x42)
		for i := 0; i <= levels; i++ {
			blob = append(blob, 0x42)
		}
		return blob
	}
	buildHashtableKeyChain := func(levels int) []byte {
		blob := []byte{}
		for i := 0; i < levels; i++ {
			blob = append(blob, 0x01, P18Hashtable)
		}
		blob = append(blob, 0x01, P18Byte, 0x01, P18Byte, 0x42)
		for i := 0; i < levels; i++ {
			blob = append(blob, P18Byte, 0x42)
		}
		return blob
	}
	for _, tc := range []struct {
		name string
		kind byte
		blob []byte
	}{
		{name: "dictionary_key", kind: P18Dictionary, blob: buildDictKeyChain(200)},
		{name: "hashtable_key", kind: P18Hashtable, blob: buildHashtableKeyChain(200)},
	} {
		got := (Parameter{Kind: tc.kind, Blob: tc.blob}).Value()
		m, ok := got.(map[interface{}]interface{})
		if !ok || len(m) != 0 {
			t.Fatalf("200-deep %s Value() = %#v, want empty map (key entry skipped)", tc.name, got)
		}
	}

	// Key-hop depth boundary: the ObjectArray key chain starts at
	// depth 1 (the dict/hashtable entry hop). At the acceptance level
	// the chain reaches its leaf and the whole value is consumed; one
	// level deeper the bound stops the key mid-chain. A key hop that
	// forgot depth+1 would accept one level deeper. Trailing sentinel
	// bytes pin the exact consumption point.
	sentinel := []byte{0xAA, 0xBB, 0xCC}
	buildTypedDictKey := func(levels int) []byte {
		blob := []byte{P18ObjectArray, P18Byte, 0x02}
		blob = append(blob, buildObjectArrayChain(levels)...)
		blob = append(blob, 0x11, 0x01, P18Byte, 0x07, 0x09)
		return append(blob, sentinel...)
	}
	buildUnknownDictKey := func(levels int) []byte {
		blob := []byte{P18Unknown, P18Byte, 0x02, P18ObjectArray}
		blob = append(blob, buildObjectArrayChain(levels)...)
		blob = append(blob, 0x11, P18Byte, 0x07, 0x09)
		return append(blob, sentinel...)
	}
	buildHashtableKey := func(levels int) []byte {
		blob := []byte{0x02, P18ObjectArray}
		blob = append(blob, buildObjectArrayChain(levels)...)
		blob = append(blob, P18Byte, 0x11, P18Byte, 0x07, P18Byte, 0x09)
		return append(blob, sentinel...)
	}
	// accept is the deepest chain the hop fully consumes (Remaining
	// stays at the sentinel); trunc is one level past the bound for
	// that hop's byte alignment, leaving the calibrated tail. Dropping
	// the hop's depth+1 shifts acceptance by one level and changes
	// the trunc Remaining.
	for _, tc := range []struct {
		name           string
		kind           byte
		blob           func(int) []byte
		accept         int
		trunc          int
		truncRemaining int
		trailing       bool // trailing hashable entry {7:9} survives at accept
	}{
		{name: "typed_dict_key", kind: P18Dictionary, blob: buildTypedDictKey, accept: 126, trunc: 127, truncRemaining: 6},
		{name: "unknown_dict_key", kind: P18Dictionary, blob: buildUnknownDictKey, accept: 126, trunc: 128, truncRemaining: 6, trailing: true},
		{name: "hashtable_key", kind: P18Hashtable, blob: buildHashtableKey, accept: 127, trunc: 128, truncRemaining: 7, trailing: true},
	} {
		r := NewBufferReader(tc.blob(tc.accept))
		got := deserialize18(r, tc.kind)
		if r.Remaining() != len(sentinel) {
			t.Fatalf("%s %d-level key Remaining = %d, want %d (fully consumed)", tc.name, tc.accept, r.Remaining(), len(sentinel))
		}
		if tc.trailing {
			m, ok := got.(map[interface{}]interface{})
			if !ok || len(m) != 1 || m[byte(0x07)] != byte(0x09) {
				t.Fatalf("%s %d-level Value = %#v, want trailing entry {7:9}", tc.name, tc.accept, got)
			}
		}

		r = NewBufferReader(tc.blob(tc.trunc))
		_ = deserialize18(r, tc.kind)
		if r.Remaining() != tc.truncRemaining {
			t.Fatalf("%s %d-level key Remaining = %d, want %d (truncated at bound)", tc.name, tc.trunc, r.Remaining(), tc.truncRemaining)
		}
	}

	// Exact value/wrapper-hop boundaries: at the accept level the leaf
	// byte is reached; one level deeper the hop truncates it. A hop
	// threading depth+2 instead of depth+1 would truncate the accept
	// case while still passing the coarse 200/100-deep checks above.
	htFollow := func(v interface{}) interface{} {
		for {
			m, ok := v.(map[interface{}]interface{})
			if !ok {
				return v
			}
			next, present := m[byte(0x01)]
			if !present {
				return v
			}
			v = next
		}
	}
	arrayFollow := func(v interface{}) interface{} {
		for {
			arr, ok := v.([]map[interface{}]interface{})
			if !ok || len(arr) == 0 {
				return v
			}
			next, present := arr[0][byte(0x01)]
			if !present {
				return v
			}
			v = next
		}
	}
	for _, tc := range []struct {
		name   string
		kind   byte
		build  func(int) []byte
		accept int
		trunc  int
		follow func(interface{}) interface{}
	}{
		{name: "dictionary_value", kind: P18Dictionary, build: buildDictChain, accept: 126, trunc: 127, follow: htFollow},
		{name: "dictionary_unknown_value", kind: P18Dictionary, build: buildUnknownDictChain, accept: 127, trunc: 128, follow: htFollow},
		{name: "hashtable_value", kind: P18Hashtable, build: buildHashtableChain, accept: 127, trunc: 128, follow: htFollow},
		{name: "dictionary_array", kind: P18DictionaryArray, build: buildDictArrayChain, accept: 62, trunc: 63, follow: arrayFollow},
		{name: "hashtable_array", kind: P18HashtableArray, build: buildHashtableArrayChain, accept: 62, trunc: 63, follow: arrayFollow},
	} {
		if got := tc.follow((Parameter{Kind: tc.kind, Blob: tc.build(tc.accept)}).Value()); got != byte(0x42) {
			t.Fatalf("%s %d-level leaf = %#v, want byte(0x42) at accept boundary", tc.name, tc.accept, got)
		}
		if got := tc.follow((Parameter{Kind: tc.kind, Blob: tc.build(tc.trunc)}).Value()); got == byte(0x42) {
			t.Fatalf("%s %d-level leaf = %#v, want truncated before the leaf byte", tc.name, tc.trunc, got)
		}
	}
}

// TestParameterValueZeroProgressDictionary verifies that a dictionary with
// zero-width key/value types breaks on zero progress instead of looping its
// full declared size per entry: nested as a value, each outer entry would
// otherwise multiply the inner loop count into quadratic work.
func TestParameterValueZeroProgressDictionary(t *testing.T) {
	blob := []byte{P18BooleanTrue, P18BooleanTrue}
	blob = appendVarint(blob, 1000)
	blob = append(blob, make([]byte, 1000)...)
	got := (Parameter{Kind: P18Dictionary, Blob: blob}).Value()
	m, ok := got.(map[interface{}]interface{})
	if !ok || len(m) != 1 || m[true] != true {
		t.Fatalf("zero-progress dict Value() = %#v, want map[true:true]", got)
	}

	// Nested amplification: 3000 outer entries each carry an inner
	// zero-progress dictionary declaring 2000000 entries. Without the
	// zero-progress break the inner loops multiply to ~6e9 iterations
	// (tens of seconds), while the break returns after one entry per
	// inner dictionary, so the 5s bound passes with orders of magnitude
	// of margin on correct code.
	const entries = 3000
	nested := []byte{P18Byte, P18Dictionary}
	nested = appendVarint(nested, entries)
	for i := 0; i < entries; i++ {
		nested = append(nested, 0x01, P18BooleanTrue, P18BooleanTrue)
		nested = appendVarint(nested, 2000000)
	}
	nested = append(nested, make([]byte, 3000000)...)

	done := make(chan interface{}, 1)
	go func() {
		done <- (Parameter{Kind: P18Dictionary, Blob: nested}).Value()
	}()
	select {
	case got := <-done:
		m, ok := got.(map[interface{}]interface{})
		if !ok || len(m) != 1 {
			t.Fatalf("nested zero-progress dict Value() = %#v, want one outer entry", got)
		}
		inner, ok := m[byte(0x01)].(map[interface{}]interface{})
		if !ok || len(inner) != 1 || inner[true] != true {
			t.Fatalf("inner zero-progress dict = %#v, want map[true:true]", m[byte(0x01)])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nested zero-progress dictionary decode did not terminate promptly")
	}
}

// TestParameterValueDeepObjectArrayAllocationBounded verifies that a
// deeply nested ObjectArray chain does not allocate a declared-size slice
// per descent level: 128 levels declaring 100000 elements each must not
// multiply into ~128 hint-sized allocations before input is consumed.
func TestParameterValueDeepObjectArrayAllocationBounded(t *testing.T) {
	const levels = 128
	const size = 100000
	blob := []byte{}
	for i := 0; i < levels; i++ {
		blob = appendVarint(blob, size)
		blob = append(blob, P18ObjectArray)
	}
	// One shared padding tail of Null element types: every level's size
	// guard passes against it, but only the deepest level's loop
	// consumes it during unwind.
	blob = append(blob, make([]byte, size)...)

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_ = (Parameter{Kind: P18ObjectArray, Blob: blob}).Value()
	runtime.ReadMemStats(&after)

	if delta := after.TotalAlloc - before.TotalAlloc; delta > 16<<20 {
		t.Fatalf("deep ObjectArray decode allocated %d bytes, want <= %d (per-level declared-size slices)", delta, 16<<20)
	}
}

// TestParameterValueNestedHashtableHintBounded verifies that a nested
// hashtable value does not allocate its declared-size hint map: the
// inner hashtable declares 100000 entries against a padding tail, and
// a single restored hint-sized allocation alone would exceed the bound
// (the first inner decode drains the blob, so one hint is exercised).
func TestParameterValueNestedHashtableHintBounded(t *testing.T) {
	const entries = 300
	blob := []byte{P18Byte, P18Hashtable}
	blob = appendVarint(blob, entries)
	for i := 0; i < entries; i++ {
		blob = append(blob, 0x01)
		blob = appendVarint(blob, 100000)
		blob = append(blob, P18Byte, 0x01, P18Byte, 0x42)
	}
	blob = append(blob, make([]byte, 100000)...)

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_ = (Parameter{Kind: P18Dictionary, Blob: blob}).Value()
	runtime.ReadMemStats(&after)

	if delta := after.TotalAlloc - before.TotalAlloc; delta > 2<<20 {
		t.Fatalf("nested hashtable decode allocated %d bytes, want <= %d (declared-size hint maps)", delta, 2<<20)
	}
}

// TestParameterValueDeepArrayWrapperAllocationBounded verifies that
// DictionaryArray/HashtableArray descent does not allocate a
// declared-size slice per nesting level: each level declares 100000
// elements against one shared padding tail that only the deepest
// level's loop consumes during unwind.
func TestParameterValueDeepArrayWrapperAllocationBounded(t *testing.T) {
	const levels = 64
	const size = 100000

	buildDictArrayChain := func() []byte {
		blob := []byte{}
		for i := 0; i < levels; i++ {
			blob = append(blob, P18Byte, P18DictionaryArray)
			blob = appendVarint(blob, size)
			blob = appendVarint(blob, 1) // one dictionary entry
			blob = append(blob, 0x01)    // entry key; value is the next level
		}
		return append(blob, make([]byte, size)...)
	}
	buildHashtableArrayChain := func() []byte {
		blob := []byte{}
		for i := 0; i < levels; i++ {
			blob = appendVarint(blob, size)
			blob = appendVarint(blob, 1) // one hashtable entry
			blob = append(blob, P18Byte, 0x01, P18HashtableArray)
		}
		return append(blob, make([]byte, size)...)
	}

	for _, tc := range []struct {
		name string
		kind byte
		blob []byte
	}{
		{name: "dictionary_array", kind: P18DictionaryArray, blob: buildDictArrayChain()},
		{name: "hashtable_array", kind: P18HashtableArray, blob: buildHashtableArrayChain()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_ = (Parameter{Kind: tc.kind, Blob: tc.blob}).Value()
			runtime.ReadMemStats(&after)
			if delta := after.TotalAlloc - before.TotalAlloc; delta > 16<<20 {
				t.Fatalf("deep %s decode allocated %d bytes, want <= %d (per-level declared-size slices)", tc.name, delta, 16<<20)
			}
		})
	}
}

// TestParameterValueNestedDictionaryHintBounded verifies that a nested
// dictionary value does not allocate its declared-size hint map: the
// inner dictionary declares 100000 entries against a padding tail, and
// a single restored hint-sized allocation alone would exceed the bound.
func TestParameterValueNestedDictionaryHintBounded(t *testing.T) {
	const entries = 300
	blob := []byte{P18Byte, P18Dictionary}
	blob = appendVarint(blob, entries)
	for i := 0; i < entries; i++ {
		blob = append(blob, 0x01, P18Byte, P18Byte)
		blob = appendVarint(blob, 100000)
		blob = append(blob, 0x01, 0x42)
	}
	blob = append(blob, make([]byte, 100000)...)

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_ = (Parameter{Kind: P18Dictionary, Blob: blob}).Value()
	runtime.ReadMemStats(&after)

	if delta := after.TotalAlloc - before.TotalAlloc; delta > 2<<20 {
		t.Fatalf("nested dictionary decode allocated %d bytes, want <= %d (declared-size hint maps)", delta, 2<<20)
	}
}

// TestMapParamsGetAnyPresentNull verifies that a MapParams entry stored
// with a nil value reports ok=true, matching Parameters presence semantics.
func TestMapParamsGetAnyPresentNull(t *testing.T) {
	params := MapParams{3: nil}

	got, ok := params.GetAny(3)
	if !ok || got != nil {
		t.Fatalf("GetAny(3) = %v, %v; want nil, true", got, ok)
	}
	if _, ok := params.GetAny(99); ok {
		t.Fatal("GetAny(99) ok = true, want false for missing key")
	}
}

// TestParameterValueUnhashableMapKey verifies that dictionary/hashtable
// entries whose key decodes to a map (nested dictionary key) are skipped
// instead of panicking on map insertion.
func TestParameterValueUnhashableMapKey(t *testing.T) {
	// Nested dictionary key encoding: kt=Byte, vt=Byte, count=1,
	// key=0x01, val=0x42 — decodes to map[interface{}]interface{}.
	nestedDictKey := []byte{P18Byte, P18Byte, 0x01, 0x01, 0x42}

	t.Run("dictionary", func(t *testing.T) {
		blob := append([]byte{P18Dictionary, P18Byte, 0x01}, nestedDictKey...)
		blob = append(blob, 0x07)
		got := (Parameter{Kind: P18Dictionary, Blob: blob}).Value()
		m, ok := got.(map[interface{}]interface{})
		if !ok || len(m) != 0 {
			t.Fatalf("Value() = %#v, want empty map (map key skipped)", got)
		}
	})

	t.Run("hashtable", func(t *testing.T) {
		blob := append([]byte{0x01, P18Dictionary}, nestedDictKey...)
		blob = append(blob, P18Byte, 0x07)
		got := (Parameter{Kind: P18Hashtable, Blob: blob}).Value()
		m, ok := got.(map[interface{}]interface{})
		if !ok || len(m) != 0 {
			t.Fatalf("Value() = %#v, want empty map (map key skipped)", got)
		}
	})
}

// TestParameterValueCompressedLongArrayLarge verifies that a six-byte
// varint element decodes to the full 64-bit zigzag value, not a truncated
// 32-bit result.
func TestParameterValueCompressedLongArrayLarge(t *testing.T) {
	blob := append([]byte{0x01}, encodeVarint64(100000000000)...)
	got := (Parameter{Kind: P18CompressedLongArray, Blob: blob}).Value()
	want := []int64{DecodeZigZag64(100000000000)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Value() = %#v, want %v", got, want)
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

// poolReuseAttempts bounds retries in tests that observe sync.Pool reuse.
// The pool may drop any Put (at random for 1 in 4 under -race), so one miss
// proves nothing, while a lost release misses on every attempt.
const poolReuseAttempts = 100

// pinPoolToOneP keeps a test's pool operations on a single P. The pool caches
// per P, so a goroutine that migrates between Put and Get can miss a buffer,
// then find it again later and mistake it for a correct release.
// LockOSThread is not enough: a locked thread can still change P.
func pinPoolToOneP(t *testing.T) {
	t.Helper()
	old := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(old) })
}

// TestParameterBufferReuseClearsBlobsAfterMalformed pins the error-path
// release in decodeParameters: a malformed scan must return its pooled
// buffer, so the next valid packet reuses the same pooled storage.
func TestParameterBufferReuseClearsBlobsAfterMalformed(t *testing.T) {
	pinPoolToOneP(t)

	validBody := []byte{0xF3, MessageTypeEventData, 1}
	validBody = appendVarint(validBody, 1)
	validBody = append(validBody, 1, P18String, 2, 'o', 'k')
	valid := buildCommandPacket(CommandTypeSendReliable, nil, validBody)

	// Malformed: string parameter claims 5 bytes but carries only 1, so
	// the scan fails partway through the entry.
	badBody := []byte{0xF3, MessageTypeEventData, 1}
	badBody = appendVarint(badBody, 1)
	badBody = append(badBody, 1, P18String, 0x05, 'a')
	malformed := buildCommandPacket(CommandTypeSendReliable, nil, badBody)

	handler := &captureParamsHandler{}
	parser := NewParser(handler)
	defer parser.Close()

	parse := func(name string, packet []byte) *Parameters {
		t.Helper()
		if err := parser.ParsePacket(packet); err != nil {
			t.Fatalf("%s ParsePacket: %v", name, err)
		}
		params, ok := handler.params.(*Parameters)
		if !ok {
			t.Fatalf("handler params type = %T, want *Parameters", handler.params)
		}
		return params
	}

	for range poolReuseAttempts {
		first := parse("valid", valid)
		parse("malformed", malformed)
		if parse("valid-after-malformed", valid) == first {
			return
		}
	}
	t.Fatalf("pooled buffer never reused after malformed scan in %d attempts: error-path release missing", poolReuseAttempts)
}

// TestParametersRange pins single-pass iteration: entries are yielded in
// table order (duplicates included) with each value decoded once.
func TestParametersRange(t *testing.T) {
	// len<cap fixture mirrors pooled parser buffers (cap retained beyond
	// len); ID 0 is a live entry and the null entry must yield a nil value.
	params := make(Parameters, 0, 8)
	params = append(params,
		Parameter{ID: 2, Kind: P18String, Blob: []byte{0x01, 'a'}},
		Parameter{ID: 1, Kind: P18CompressedInt, Blob: []byte{0xC8, 0x01}},
		Parameter{ID: 2, Kind: P18String, Blob: []byte{0x01, 'c'}},
		Parameter{ID: 0, Kind: P18IntZero},
		Parameter{ID: 3, Kind: P18Null},
	)
	var ids []byte
	values := make(map[byte][]any)
	params.Range(func(id byte, value any) {
		ids = append(ids, id)
		values[id] = append(values[id], value)
	})
	if !reflect.DeepEqual(ids, []byte{2, 1, 2, 0, 3}) {
		t.Fatalf("Range ids = %v, want [2 1 2 0 3] in table order", ids)
	}
	if got := values[2]; !reflect.DeepEqual(got, []any{"a", "c"}) {
		t.Fatalf("Range values[2] = %v, want [a c]", got)
	}
	if got := values[1]; !reflect.DeepEqual(got, []any{int32(100)}) {
		t.Fatalf("Range values[1] = %v, want [100]", got)
	}
	if got := values[0]; !reflect.DeepEqual(got, []any{int32(0)}) {
		t.Fatalf("Range values[0] = %v, want [0] for live ID-0 entry", got)
	}
	if got := values[3]; !reflect.DeepEqual(got, []any{nil}) {
		t.Fatalf("Range values[3] = %v, want [nil] for present-null entry", got)
	}

	// Decode-once: ranging the table allocates only the two string
	// conversions; decoding any entry twice would exceed that.
	allocs := testing.AllocsPerRun(100, func() {
		params.Range(func(byte, any) {})
	})
	// Measured 2.0 in both normal and -race builds (two string decodes);
	// a discarded second decode per entry would raise this to 4.
	if allocs > 2 {
		t.Fatalf("Range allocations = %.1f, want at most 2 (one decode per entry)", allocs)
	}
}

// TestParametersRangeWhere pins selective iteration: want sees every entry,
// accepted ones are yielded in table order, and rejected ones never decoded.
func TestParametersRangeWhere(t *testing.T) {
	params := Parameters{
		{ID: 2, Kind: P18String, Blob: []byte{0x01, 'a'}},
		{ID: 1, Kind: P18String, Blob: []byte{0x01, 'b'}},
		{ID: 2, Kind: P18String, Blob: []byte{0x01, 'c'}},
		{ID: 3, Kind: P18Null},
	}
	var asked, ids []byte
	var values []any
	params.RangeWhere(func(id byte) bool {
		asked = append(asked, id)
		return id != 1
	}, func(id byte, value any) {
		ids = append(ids, id)
		values = append(values, value)
	})
	if !reflect.DeepEqual(asked, []byte{2, 1, 2, 3}) {
		t.Fatalf("want calls = %v, want one per entry in table order", asked)
	}
	if !reflect.DeepEqual(ids, []byte{2, 2, 3}) || !reflect.DeepEqual(values, []any{"a", "c", nil}) {
		t.Fatalf("RangeWhere yielded %v = %v, want [2 2 3] = [a c <nil>]", ids, values)
	}

	// Decoding any of the string entries would allocate.
	allocs := testing.AllocsPerRun(100, func() {
		params.RangeWhere(func(byte) bool { return false }, func(byte, any) {})
	})
	if allocs != 0 {
		t.Fatalf("RangeWhere allocations = %.1f, want 0 when every entry is rejected", allocs)
	}
}

func TestMapParamsRangeWhere(t *testing.T) {
	params := MapParams{1: "a", 2: nil, 3: "c"}
	got := make(map[byte]any)
	params.RangeWhere(func(id byte) bool { return id != 1 }, func(id byte, value any) {
		got[id] = value
	})
	if want := (map[byte]any{2: nil, 3: "c"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("RangeWhere = %v, want %v", got, want)
	}
}

// TestMapParamsRange pins iteration over unique keys with stored values.
func TestMapParamsRange(t *testing.T) {
	params := MapParams{1: "a", 2: int32(7), 3: nil}
	got := make(map[byte]any)
	calls := 0
	params.Range(func(id byte, value any) {
		calls++
		got[id] = value
	})
	if calls != 3 {
		t.Fatalf("Range calls = %d, want 3 (one per unique key, including present-nil)", calls)
	}
	if !reflect.DeepEqual(got, map[byte]any{1: "a", 2: int32(7), 3: nil}) {
		t.Fatalf("Range = %v, want map[1:a 2:7 3:nil]", got)
	}
	if v, ok := got[3]; !ok || v != nil {
		t.Fatalf("Range present-nil key 3 = %v, %v; want nil, true", v, ok)
	}
}
