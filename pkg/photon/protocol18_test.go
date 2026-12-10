package photon

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestDeserialize18_SimpleTypes(t *testing.T) {
	tests := []struct {
		name     string
		typeCode byte
		data     []byte
		want     interface{}
	}{
		{"boolean_true", P18Boolean, []byte{0x01}, true},
		{"boolean_false", P18Boolean, []byte{0x00}, false},
		{"boolean_true_const", P18BooleanTrue, []byte{}, true},
		{"boolean_false_const", P18BooleanFalse, []byte{}, false},
		{"byte", P18Byte, []byte{0x42}, byte(0x42)},
		{"byte_zero", P18ByteZero, []byte{}, byte(0)},
		{"short", P18Short, []byte{0x34, 0x12}, int16(0x1234)},
		{"short_zero", P18ShortZero, []byte{}, int16(0)},
		{"float", P18Float, []byte{0x00, 0x00, 0x80, 0x3F}, float32(1.0)},
		{"float_zero", P18FloatZero, []byte{}, float32(0)},
		{"double", P18Double, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xF0, 0x3F}, float64(1.0)},
		{"double_zero", P18DoubleZero, []byte{}, float64(0)},
		{"null", P18Null, []byte{}, nil},
		{"int_zero", P18IntZero, []byte{}, int32(0)},
		{"long_zero", P18LongZero, []byte{}, int64(0)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewBufferReader(tt.data)
			got := deserialize18(r, tt.typeCode)
			if got != tt.want {
				t.Errorf("expected %v (%T), got %v (%T)", tt.want, tt.want, got, got)
			}
		})
	}
}

func TestDeserialize18_CompressedInt(t *testing.T) {
	r := NewBufferReader([]byte{0x00})
	got := deserialize18(r, P18CompressedInt)
	if got != int32(0) {
		t.Errorf("expected 0, got %v", got)
	}

	// varint 1 -> zigzag -1
	r = NewBufferReader([]byte{0x01})
	got = deserialize18(r, P18CompressedInt)
	if got != int32(-1) {
		t.Errorf("expected -1, got %v", got)
	}

	// varint 2 -> zigzag 1
	r = NewBufferReader([]byte{0x02})
	got = deserialize18(r, P18CompressedInt)
	if got != int32(1) {
		t.Errorf("expected 1, got %v", got)
	}
}

func TestDeserialize18_SmallInts(t *testing.T) {
	// Int1: single byte value
	r := NewBufferReader([]byte{42})
	got := deserialize18(r, P18Int1)
	if got != int32(42) {
		t.Errorf("Int1: expected 42, got %v", got)
	}

	// Int1Negative: single byte negated
	r = NewBufferReader([]byte{42})
	got = deserialize18(r, P18Int1Negative)
	if got != int32(-42) {
		t.Errorf("Int1Negative: expected -42, got %v", got)
	}

	// Int2: uint16 LE
	r = NewBufferReader([]byte{0x34, 0x12})
	got = deserialize18(r, P18Int2)
	if got != int32(0x1234) {
		t.Errorf("Int2: expected %d, got %v", 0x1234, got)
	}

	// Long1
	r = NewBufferReader([]byte{7})
	got = deserialize18(r, P18Long1)
	if got != int64(7) {
		t.Errorf("Long1: expected 7, got %v", got)
	}
}

func TestDeserialize18_String(t *testing.T) {
	// "hi" - varint length 2, then "hi"
	r := NewBufferReader([]byte{0x02, 'h', 'i'})
	got := deserialize18(r, P18String)
	if got != "hi" {
		t.Errorf("expected 'hi', got %v", got)
	}

	// empty string
	r = NewBufferReader([]byte{0x00})
	got = deserialize18(r, P18String)
	if got != "" {
		t.Errorf("expected '', got %v", got)
	}
}

func TestDeserializeShortArray18(t *testing.T) {
	// 3 shorts: [10, 20, -1] in LE
	data := []byte{
		0x03,       // array length = 3
		0x0A, 0x00, // 10
		0x14, 0x00, // 20
		0xFF, 0xFF, // -1
	}
	r := NewBufferReader(data)
	arr := deserializeShortArray18(r)
	if len(arr) != 3 {
		t.Fatalf("expected 3 elements, got %d", len(arr))
	}
	if arr[0] != 10 || arr[1] != 20 || arr[2] != -1 {
		t.Errorf("expected [10, 20, -1], got %v", arr)
	}
}

func TestDeserializeShortArray18_OverflowProtection(t *testing.T) {
	// Crafted varint that decodes to a huge array length but with very few bytes remaining.
	// arrLen = 0x80000002 (2147483650), elemSize = 2
	// Old code: int(arrLen*2) = int(0x00000004) = 4 > remaining -> might pass or fail depending on remaining
	// New code: arrLen > remaining/2 -> 2147483650 > small_number -> rejects
	// Encode 0x80000002 as varint: byte0=0x82, byte1=0x80, byte2=0x80, byte3=0x80, byte4=0x04
	// (0x80000002 = 2147483650)
	// Varint encoding: 0x02|0x80, 0x00|0x80, 0x00|0x80, 0x00|0x80, 0x04
	// Check: (2) | (0<<7) | (0<<14) | (0<<21) | (4<<28) = 2 + 0 + 0 + 0 + 0x40000000 = 0x40000002
	// That's not right. Let me compute: we want 0x80000002
	// Bits: 10 00000 00000000 00000000 00000010
	// Group by 7 from LSB: 0000010 | 0000000 | 0000000 | 0000000 | 0000100 (5 groups)
	// Wait: 0x80000002 = 2^31 + 2
	// In 7-bit groups (LSB first):
	//   2 & 0x7F = 0x02, shift >> 7
	//   0 & 0x7F = 0x00, shift >> 7
	//   0 & 0x7F = 0x00, shift >> 7
	//   0 & 0x7F = 0x00, shift >> 7
	//   (0x80000002 >> 28) & 0x0F = 0x08
	// So varint bytes: 0x82, 0x80, 0x80, 0x80, 0x08
	data := []byte{
		0x82, 0x80, 0x80, 0x80, 0x08, // varint = 0x80000002
		0xFF, 0xFF, // only 2 bytes of data (1 short)
	}
	r := NewBufferReader(data)
	arr := deserializeShortArray18(r)
	if arr != nil {
		t.Errorf("expected nil (overflow protection), got %v", arr)
	}
}

func TestDeserializeFloatArray18(t *testing.T) {
	// 2 floats: [1.0, -1.0] in LE
	data := []byte{
		0x02,
		0x00, 0x00, 0x80, 0x3F, // 1.0
		0x00, 0x00, 0x80, 0xBF, // -1.0
	}
	r := NewBufferReader(data)
	arr := deserializeFloatArray18(r)
	if len(arr) != 2 {
		t.Fatalf("expected 2 elements, got %d", len(arr))
	}
	if arr[0] != 1.0 || arr[1] != -1.0 {
		t.Errorf("expected [1.0, -1.0], got %v", arr)
	}
}

func TestDeserializeFloatArray18_OverflowProtection(t *testing.T) {
	// arrLen = 0x80000002, elemSize = 4
	// old code: int(0x80000002*4) = int(0x00000008) = 8
	// new code: 0x80000002 > remaining/4
	data := []byte{
		0x82, 0x80, 0x80, 0x80, 0x08, // varint = 0x80000002
		0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
	}
	r := NewBufferReader(data)
	arr := deserializeFloatArray18(r)
	if arr != nil {
		t.Errorf("expected nil (overflow protection), got %v", arr)
	}
}

func TestDeserializeDoubleArray18(t *testing.T) {
	// 1 double: [1.0] in LE
	data := []byte{
		0x01,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xF0, 0x3F,
	}
	r := NewBufferReader(data)
	arr := deserializeDoubleArray18(r)
	if len(arr) != 1 {
		t.Fatalf("expected 1 element, got %d", len(arr))
	}
	if arr[0] != 1.0 {
		t.Errorf("expected [1.0], got %v", arr)
	}
}

func TestDeserializeDoubleArray18_OverflowProtection(t *testing.T) {
	// arrLen = 0x80000002, elemSize = 8
	// old code: int(0x80000002*8) = int(0x00000010) = 16
	// new code: 0x80000002 > remaining/8
	data := []byte{
		0x82, 0x80, 0x80, 0x80, 0x08,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	}
	r := NewBufferReader(data)
	arr := deserializeDoubleArray18(r)
	if arr != nil {
		t.Errorf("expected nil (overflow protection), got %v", arr)
	}
}

func TestDeserializeByteArray18(t *testing.T) {
	data := []byte{0x03, 0xAA, 0xBB, 0xCC}
	r := NewBufferReader(data)
	arr := deserializeByteArray18(r)
	if len(arr) != 3 {
		t.Fatalf("expected 3 bytes, got %d", len(arr))
	}
	if arr[0] != 0xAA || arr[1] != 0xBB || arr[2] != 0xCC {
		t.Errorf("expected [0xAA, 0xBB, 0xCC], got %v", arr)
	}
}

func TestDeserializeStringArray18(t *testing.T) {
	// ["ab", "c"]
	data := []byte{
		0x02,           // 2 strings
		0x02, 'a', 'b', // "ab"
		0x01, 'c', // "c"
	}
	r := NewBufferReader(data)
	arr := deserializeStringArray18(r)
	if len(arr) != 2 {
		t.Fatalf("expected 2 strings, got %d", len(arr))
	}
	if arr[0] != "ab" || arr[1] != "c" {
		t.Errorf("expected ['ab', 'c'], got %v", arr)
	}
}

func TestDeserializeCompressedIntArray18(t *testing.T) {
	// [0, -1, 1] -> varints: 0(zigzag 0), 1(zigzag -1), 2(zigzag 1)
	data := []byte{0x03, 0x00, 0x01, 0x02}
	r := NewBufferReader(data)
	arr := deserializeCompressedIntArray18(r)
	if len(arr) != 3 {
		t.Fatalf("expected 3 elements, got %d", len(arr))
	}
	if arr[0] != 0 || arr[1] != -1 || arr[2] != 1 {
		t.Errorf("expected [0, -1, 1], got %v", arr)
	}
}

func TestDeserializeBooleanArray18(t *testing.T) {
	// 10 booleans packed in 2 bytes: 0b00000011, 0b00000001
	// bits: 1,1,0,0,0,0,0,0, 1,0,0,0,0,0,0,0
	data := []byte{0x0A, 0x03, 0x01}
	r := NewBufferReader(data)
	arr := deserializeBooleanArray18(r)
	if len(arr) != 10 {
		t.Fatalf("expected 10 elements, got %d", len(arr))
	}
	expected := []bool{true, true, false, false, false, false, false, false, true, false}
	for i, want := range expected {
		if arr[i] != want {
			t.Errorf("index %d: expected %v, got %v", i, want, arr[i])
		}
	}
}

func TestDeserializeDictionary18(t *testing.T) {
	// keyType=CompressedInt(9), valueType=String(7), size=2
	// entry: key=varint 0 (zigzag 0=0), value="x"
	// entry: key=varint 2 (zigzag 1), value="y"
	data := []byte{
		0x09, 0x07, // keyType=P18CompressedInt, valueType=P18String
		0x02,      // size=2
		0x00,      // key: varint 0 -> zigzag 0
		0x01, 'x', // value: string len=1 "x"
		0x02,      // key: varint 2 -> zigzag 1
		0x01, 'y', // value: string len=1 "y"
	}
	r := NewBufferReader(data)
	dict := deserializeDictionary18(r, 0)
	if dict == nil {
		t.Fatal("expected non-nil dictionary")
	}
	if len(dict) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(dict))
	}
	if dict[int32(0)] != "x" {
		t.Errorf("dict[0]: expected 'x', got %v", dict[int32(0)])
	}
	if dict[int32(1)] != "y" {
		t.Errorf("dict[1]: expected 'y', got %v", dict[int32(1)])
	}
}

func TestDeserializeHashtable18(t *testing.T) {
	// size=2, each entry: [keyType][key][valueType][value]
	data := []byte{
		0x02,       // size=2
		0x09, 0x00, // keyType=CompressedInt, key=varint 0 (zigzag 0)
		0x07, 0x01, 'A', // valueType=String, "A"
		0x09, 0x02, // keyType=CompressedInt, key=varint 2 (zigzag 1)
		0x07, 0x01, 'B', // valueType=String, "B"
	}
	r := NewBufferReader(data)
	dict := deserializeHashtable18(r, 0)
	if dict == nil {
		t.Fatal("expected non-nil hashtable")
	}
	if len(dict) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(dict))
	}
}

func TestDeserializeObjectArray18(t *testing.T) {
	// [1, "hi"] -> types: CompressedInt, String
	data := []byte{
		0x02,       // 2 elements
		0x09, 0x00, // CompressedInt, varint 0 (zigzag 0)
		0x07, 0x02, 'h', 'i', // String, len=2 "hi"
	}
	r := NewBufferReader(data)
	arr := deserializeObjectArray18(r, 0)
	if len(arr) != 2 {
		t.Fatalf("expected 2 elements, got %d", len(arr))
	}
	if arr[0] != int32(0) {
		t.Errorf("element 0: expected int32(0), got %v", arr[0])
	}
	if arr[1] != "hi" {
		t.Errorf("element 1: expected 'hi', got %v", arr[1])
	}
}

func TestDeserializeCustomType18(t *testing.T) {
	// typeCode=5, length=3, data=[1,2,3]
	data := []byte{0x05, 0x03, 0x01, 0x02, 0x03}
	r := NewBufferReader(data)
	got := deserializeCustomType18(r, 0)
	m, ok := got.(map[string]interface{})
	if !ok {
		t.Fatalf("expected map, got %T", got)
	}
	if m["customTypeCode"] != byte(5) {
		t.Errorf("expected typeCode 5, got %v", m["customTypeCode"])
	}
	dataBytes, ok := m["data"].([]byte)
	if !ok {
		t.Fatalf("expected []byte, got %T", m["data"])
	}
	if len(dataBytes) != 3 || dataBytes[0] != 1 || dataBytes[1] != 2 || dataBytes[2] != 3 {
		t.Errorf("expected [1,2,3], got %v", dataBytes)
	}
}

func TestDeserializeCustomTypeArray18(t *testing.T) {
	// typeCode=5, arrayLen=2, each element: [length][data]
	data := []byte{
		0x02,             // array length = 2
		0x05,             // custom type code
		0x02, 0xAA, 0xBB, // elem 0: len=2, data
		0x01, 0xCC, // elem 1: len=1, data
	}
	r := NewBufferReader(data)
	arr := deserializeCustomTypeArray18(r)
	if len(arr) != 2 {
		t.Fatalf("expected 2 elements, got %d", len(arr))
	}
}

func TestDeserializeHashtableArray18(t *testing.T) {
	// arrayLen=2, each element is a hashtable
	data := []byte{
		0x02, // array length = 2
		0x00, // hashtable 0: empty (size=0)
		0x00, // hashtable 1: empty (size=0)
	}
	r := NewBufferReader(data)
	arr := deserializeHashtableArray18(r, 0)
	if arr == nil {
		t.Fatal("expected non-nil array")
	}
}

func TestDeserializeDictionaryArray18(t *testing.T) {
	// keyType=CompressedInt(9), valueType=CompressedInt(9), arrayLen=1
	// dict 0: size=1, entry: key=0, value=0
	data := []byte{
		0x09, 0x09, // keyType, valueType
		0x01, // array length = 1
		0x01, // dict 0: entry count = 1
		0x00, // key: varint 0
		0x00, // value: varint 0
	}
	r := NewBufferReader(data)
	arr := deserializeDictionaryArray18(r, 0)
	if arr == nil {
		t.Fatal("expected non-nil array")
	}
	if len(arr) != 1 {
		t.Fatalf("expected 1 dict, got %d", len(arr))
	}
}

func TestDeserialize18_UnknownType(t *testing.T) {
	r := NewBufferReader([]byte{0x01, 0x02})
	got := deserialize18(r, 1)
	if got != nil {
		t.Errorf("expected nil for unknown type, got %v", got)
	}
}

func TestDeserialize18_CustomTypeSlim(t *testing.T) {
	// Slim code 128 -> typeCode = 128 - 128 = 0
	// Then reads length + data
	data := []byte{0x02, 0xAA, 0xBB}
	r := NewBufferReader(data)
	got := deserialize18(r, P18CustomTypeSlim)
	m, ok := got.(map[string]interface{})
	if !ok {
		t.Fatalf("expected map, got %T", got)
	}
	if m["customTypeCode"] != byte(0) {
		t.Errorf("expected typeCode 0, got %v", m["customTypeCode"])
	}
}

func TestVarintRoundTrip(t *testing.T) {
	// Verify that ReadVarint32 can decode what a correct encoder would produce
	values := []uint32{0, 1, 127, 128, 16383, 16384, 2097151, 2097152, 268435455, 268435456, math.MaxUint32}
	for _, v := range values {
		encoded := encodeVarint32(v)
		r := NewBufferReader(encoded)
		got, err := r.ReadVarint32()
		if err != nil {
			t.Errorf("ReadVarint32(%d): unexpected error: %v", v, err)
			continue
		}
		if got != v {
			t.Errorf("ReadVarint32: expected %d, got %d (encoded: %v)", v, got, encoded)
		}
	}
}

func TestVarint64RoundTrip(t *testing.T) {
	values := []uint64{0, 1, 127, 128, 16384, math.MaxUint32, math.MaxInt64, math.MaxUint64}
	for _, v := range values {
		encoded := encodeVarint64(v)
		r := NewBufferReader(encoded)
		got, err := r.ReadVarint64()
		if err != nil {
			t.Errorf("ReadVarint64(%d): unexpected error: %v", v, err)
			continue
		}
		if got != v {
			t.Errorf("ReadVarint64: expected %d, got %d (encoded: %v)", v, got, encoded)
		}
	}
}

// encodeVarint32 encodes a uint32 as a protobuf-style varint.
func encodeVarint32(v uint32) []byte {
	var buf []byte
	for v >= 0x80 {
		buf = append(buf, byte(v)|0x80)
		v >>= 7
	}
	buf = append(buf, byte(v))
	return buf
}

// encodeVarint64 encodes a uint64 as a protobuf-style varint.
func encodeVarint64(v uint64) []byte {
	var buf []byte
	for v >= 0x80 {
		buf = append(buf, byte(v)|0x80)
		v >>= 7
	}
	buf = append(buf, byte(v))
	return buf
}

type scanEntry struct {
	id   byte
	kind byte
	blob []byte
}

func buildParameterTable(entries []scanEntry) []byte {
	data := appendVarint(nil, uint32(len(entries)))
	for _, e := range entries {
		data = append(data, e.id, e.kind)
		data = append(data, e.blob...)
	}
	return data
}

func TestScanParameters18Differential(t *testing.T) {
	entries := []scanEntry{
		{1, P18Boolean, []byte{0x01}},
		{2, P18Byte, []byte{0x42}},
		{3, P18Short, []byte{0x34, 0x12}},
		{4, P18Float, []byte{0x00, 0x00, 0x80, 0x3F}},
		{5, P18Double, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xF0, 0x3F}},
		{6, P18String, []byte{0x02, 'o', 'k'}},
		{7, P18Null, nil},
		{8, P18CompressedInt, []byte{0x02}},
		{9, P18CompressedLong, []byte{0x02}},
		{10, P18Int1, []byte{0x2A}},
		{11, P18Int1Negative, []byte{0x2A}},
		{12, P18Int2, []byte{0x34, 0x12}},
		{13, P18Int2Negative, []byte{0x34, 0x12}},
		{14, P18Long1, []byte{0x07}},
		{15, P18Long1Negative, []byte{0x07}},
		{16, P18Long2, []byte{0x34, 0x12}},
		{17, P18Long2Negative, []byte{0x34, 0x12}},
		{18, P18Custom, []byte{0x05, 0x02, 0xAA, 0xBB}},
		{19, P18CustomTypeSlim + 5, []byte{0x02, 0xAA, 0xBB}},
		{20, P18BooleanFalse, nil},
		{21, P18BooleanTrue, nil},
		{22, P18ShortZero, nil},
		{23, P18IntZero, nil},
		{24, P18LongZero, nil},
		{25, P18FloatZero, nil},
		{26, P18DoubleZero, nil},
		{27, P18ByteZero, nil},
		{28, P18Dictionary, []byte{0x09, 0x07, 0x01, 0x02, 0x02, 'o', 'k'}},
		{29, P18Hashtable, []byte{0x01, 0x09, 0x02, 0x07, 0x02, 'o', 'k'}},
		{30, P18ObjectArray, []byte{0x02, 0x1E, 0x07, 0x02, 'o', 'k'}},
		{31, P18Array, []byte{0x02, 0x1E, 0x07, 0x02, 'o', 'k'}},
		{32, P18BooleanArray, []byte{0x0A, 0xFF, 0x03}},
		{33, P18ByteArray, []byte{0x03, 0xAA, 0xBB, 0xCC}},
		{34, P18ShortArray, []byte{0x02, 0x01, 0x00, 0x02, 0x00}},
		{35, P18FloatArray, append([]byte{0x02}, append(float32LE(1), float32LE(2)...)...)},
		{36, P18DoubleArray, append([]byte{0x01}, make([]byte, 8)...)},
		{37, P18StringArray, []byte{0x02, 0x01, 'a', 0x02, 'b', 'c'}},
		{38, P18CompressedIntArray, []byte{0x02, 0x02, 0x04}},
		{39, P18CompressedLongArray, []byte{0x01, 0x02}},
		{40, P18CustomTypeArray, []byte{0x01, 0x05, 0x02, 0xAA, 0xBB}},
		{41, P18DictionaryArray, []byte{0x09, 0x07, 0x01, 0x01, 0x02, 0x02, 'o', 'k'}},
		{42, P18HashtableArray, []byte{0x01, 0x01, 0x09, 0x02, 0x07, 0x02, 'o', 'k'}},
		{43, P18CustomTypeSlim, []byte{0x02, 0xAA, 0xBB}},
		// Zero-width top-level type: P18Unknown consumes no value bytes.
		{44, P18Unknown, nil},
		// Dictionary with omitted key/value types; each entry carries an
		// inline type byte that the scanner and decoder must consume.
		{45, P18Dictionary, []byte{0x00, 0x00, 0x01, P18Byte, 0x42, P18Short, 0x34, 0x12}},
		// Boolean-array boundary counts: empty and a multiple of 8, where the
		// packed-byte ceil division must not over-skip.
		{46, P18BooleanArray, []byte{0x00}},
		{47, P18BooleanArray, []byte{0x08, 0xFF}},
		// Multi-byte varint counts (128 encodes as two bytes): a single-byte
		// read would desynchronize every later parameter.
		{48, P18String, append(appendVarint(nil, 128), bytes.Repeat([]byte{'a'}, 128)...)},
		{49, P18ByteArray, append(appendVarint(nil, 128), bytes.Repeat([]byte{0xAB}, 128)...)},
		{50, P18BooleanArray, append(appendVarint(nil, 128), make([]byte, 16)...)},
		// readCount18 (string/compressed/object/dict/hashtable collections)
		// must also read the multi-byte count, not a single byte.
		{51, P18StringArray, append(appendVarint(nil, 128), bytes.Repeat([]byte{0x01, 'a'}, 128)...)},
		// Two-byte CompressedInt varint: a single-byte read would desync.
		{52, P18CompressedInt, appendVarint(nil, 300)},
		// Six-byte CompressedLongArray element: a 32-bit read would overflow.
		{53, P18CompressedLongArray, append([]byte{0x01}, encodeVarint64(100000000000)...)},
		// Six-byte scalar CompressedLong: scanning it with a 32-bit read
		// would overflow instead of consuming the whole varint.
		{54, P18CompressedLong, encodeVarint64(100000000000)},
		// Empty custom type array: the inline type byte is consumed even
		// when the element count is zero.
		{55, P18CustomTypeArray, []byte{0x00, 0x05}},
		// Multi-byte CompressedIntArray elements: a 1-byte element read
		// would desynchronize every later parameter.
		{56, P18CompressedIntArray, append(appendVarint(nil, 2), append(appendVarint(nil, 300), appendVarint(nil, 40000)...)...)},
	}

	data := buildParameterTable(entries)
	r := NewBufferReader(data)
	params, err := scanParameters18(r, nil)
	if err != nil {
		t.Fatalf("scanParameters18: %v", err)
	}
	if got := len(params); got != len(entries) {
		t.Fatalf("len(params) = %d, want %d", got, len(entries))
	}
	if got := r.Offset(); got != len(data) {
		t.Fatalf("scanner offset = %d, want %d", got, len(data))
	}
	for i, want := range entries {
		got := params[i]
		if got.ID != want.id || got.Kind != want.kind {
			t.Fatalf("param %d = {ID:%d Kind:%d}, want {ID:%d Kind:%d}", i, got.ID, got.Kind, want.id, want.kind)
		}
		if !bytes.Equal(got.Blob, want.blob) {
			t.Fatalf("param %d blob = %v, want %v", i, got.Blob, want.blob)
		}
		dr := NewBufferReader(got.Blob)
		_ = deserialize18(dr, got.Kind)
		if dr.Remaining() != 0 {
			t.Fatalf("param %d (%d) decoder left %d bytes; scanner/decoder disagree", i, got.Kind, dr.Remaining())
		}
	}

	// Single-parameter tables whose collection ends exactly at the packet
	// end: Remaining() equals the count/packed size at the guard, so a
	// '>=' guard mutant would wrongly reject these valid tables. The
	// multi-byte counts also pin full varint count reads at the
	// CompressedInt/Object/Hashtable/Dictionary/CustomType readCount18
	// sites, not only at StringArray.
	exactEnd := []struct {
		name string
		kind byte
		blob []byte
	}{
		{name: "objectarray_count_equals_remaining", kind: P18ObjectArray, blob: []byte{0x02, P18ByteZero, P18ByteZero}},
		{name: "booleanarray_packed_equals_remaining", kind: P18BooleanArray, blob: []byte{0x08, 0xFF}},
		{name: "bytearray_exact_fit", kind: P18ByteArray, blob: []byte{0x03, 0xAA, 0xBB, 0xCC}},
		{name: "compressedintarray_multibyte_count", kind: P18CompressedIntArray, blob: append(appendVarint(nil, 128), bytes.Repeat([]byte{0x00}, 128)...)},
		{name: "objectarray_multibyte_count", kind: P18ObjectArray, blob: append(appendVarint(nil, 128), bytes.Repeat([]byte{P18String, 0x00}, 128)...)},
		{name: "hashtable_multibyte_count", kind: P18Hashtable, blob: append(appendVarint(nil, 128), bytes.Repeat([]byte{P18String, 0x01, 'A', P18ByteZero}, 128)...)},
		{name: "dictionary_multibyte_count", kind: P18Dictionary, blob: append([]byte{P18Byte, P18ByteZero}, append(appendVarint(nil, 128), bytes.Repeat([]byte{0x01}, 128)...)...)},
		{name: "customtypearray_multibyte_count", kind: P18CustomTypeArray, blob: append(append(appendVarint(nil, 128), 0x05), bytes.Repeat([]byte{0x00}, 128)...)},
		{name: "compressedlongarray_multibyte_count", kind: P18CompressedLongArray, blob: append(appendVarint(nil, 128), bytes.Repeat([]byte{0x00}, 128)...)},
		{name: "dictionaryarray_multibyte_count", kind: P18DictionaryArray, blob: append([]byte{P18Byte, P18ByteZero}, append(appendVarint(nil, 128), bytes.Repeat([]byte{0x01, 0x01}, 128)...)...)},
		{name: "hashtablearray_multibyte_count", kind: P18HashtableArray, blob: append(appendVarint(nil, 128), bytes.Repeat([]byte{0x01, P18Byte, 0x01, P18ByteZero}, 128)...)},
	}
	for _, tc := range exactEnd {
		t.Run(tc.name, func(t *testing.T) {
			data := buildParameterTable([]scanEntry{{1, tc.kind, tc.blob}})
			r := NewBufferReader(data)
			params, err := scanParameters18(r, nil)
			if err != nil {
				t.Fatalf("scanParameters18: %v", err)
			}
			if len(params) != 1 || r.Offset() != len(data) {
				t.Fatalf("params=%d offset=%d, want 1/%d", len(params), r.Offset(), len(data))
			}
		})
	}
}

func TestScanParameters18Truncated(t *testing.T) {
	// Table claims two parameters but contains one complete entry with a
	// payload, so the count guard passes and the second entry read underflows.
	data := appendVarint(nil, 2)
	data = append(data, 1, P18String, 0x01, 'a')
	r := NewBufferReader(data)
	if _, err := scanParameters18(r, nil); !errors.Is(err, ErrBufferUnderflow) {
		t.Fatalf("scanParameters18 error = %v, want ErrBufferUnderflow", err)
	}

	// Header truncations: a dangling entry ID (kind byte missing), a
	// missing count, and an unterminated count varint must all reject
	// instead of being accepted as an empty/Unknown-kind table.
	cases := []struct {
		name string
		data []byte
	}{
		{name: "dangling_id", data: append(appendVarint(nil, 2), 1, P18String, 0x01, 'a', 0x02)},
		{name: "missing_count", data: nil},
		{name: "unterminated_count", data: []byte{0x80}},
		// Second entry's ID byte is missing entirely (the first entry is
		// a 4-byte string so the count guard passes).
		{name: "missing_parameter_id", data: append(appendVarint(nil, 2), 7, P18String, 0x01, 'a')},
		// Truncated elements inside leaf collection loops: ignoring the
		// element error would accept these tables instead of failing.
		{name: "string_array_truncated_element", data: append(appendVarint(nil, 1), 1, P18StringArray, 0x02, 0x01, 'a', 0x05, 'b')},
		{name: "compressed_int_array_truncated_varint", data: append(appendVarint(nil, 1), 1, P18CompressedIntArray, 0x02, 0x02, 0x80)},
		{name: "custom_type_array_truncated_element", data: append(appendVarint(nil, 1), 1, P18CustomTypeArray, 0x02, 0x05, 0x01, 'a', 0x05, 'b')},
		// Leaf values ending mid-value: fixed-size skips, sized-string
		// length varints, and scalar/compressed varints must all fail
		// instead of delivering a short Blob.
		{name: "byte_truncated", data: append(appendVarint(nil, 1), 1, P18Byte)},
		{name: "float_truncated", data: append(appendVarint(nil, 1), 1, P18Float, 0x00, 0x00)},
		{name: "short_truncated", data: append(appendVarint(nil, 1), 1, P18Short, 0x00)},
		{name: "double_truncated", data: append(appendVarint(nil, 1), 1, P18Double, 0x00, 0x00, 0x00)},
		{name: "string_size_varint_truncated", data: append(appendVarint(nil, 1), 1, P18String, 0x80)},
		{name: "compressed_int_truncated", data: append(appendVarint(nil, 1), 1, P18CompressedInt, 0x80)},
		{name: "compressed_long_truncated", data: append(appendVarint(nil, 1), 1, P18CompressedLong, 0x80)},
		{name: "compressed_long_array_truncated_element", data: append(appendVarint(nil, 1), 1, P18CompressedLongArray, 0x01, 0x80)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewBufferReader(tc.data)
			if _, err := scanParameters18(r, nil); !errors.Is(err, ErrBufferUnderflow) {
				t.Fatalf("scanParameters18(%s) error = %v, want ErrBufferUnderflow", tc.name, err)
			}
		})
	}
}

func TestScanParameters18ValueTruncated(t *testing.T) {
	// These tables pass the count guard and fail inside the value scanner,
	// covering scanSized18, readCount18 and scanFixedArray18 overruns.
	cases := []struct {
		name string
		blob []byte
	}{
		{name: "string_size_overrun", blob: []byte{1, P18String, 0x05, 0xAA}},
		{name: "string_array_count_overrun", blob: []byte{1, P18StringArray, 0x05, 0x01, 0xAA}},
		{name: "byte_array_count_overrun", blob: []byte{1, P18ByteArray, 0x05, 0xAA}},
		// Count 9 packs into two bytes; only one is present.
		{name: "boolean_array_overrun", blob: []byte{1, P18BooleanArray, 0x09, 0xFF}},
		{name: "short_array_element_overrun", blob: []byte{1, P18ShortArray, 0x05, 0x01, 0x00}},
		// Sole-parameter branches with no nested collection: discarding
		// any one branch's error would accept these truncated values.
		{name: "slim_size_overrun", blob: []byte{1, P18CustomTypeSlim + 1, 0x05, 0xAA}},
		{name: "custom_missing_type", blob: []byte{1, P18Custom}},
		{name: "custom_size_overrun", blob: []byte{1, P18Custom, 0x7F, 0x05, 0xAA}},
		{name: "compressed_int_unterminated", blob: []byte{1, P18CompressedInt, 0x80}},
		{name: "compressed_int_overflow", blob: append([]byte{1, P18CompressedInt}, encodeVarint64(1<<35)...)},
		{name: "compressed_long_unterminated", blob: []byte{1, P18CompressedLong, 0x80}},
		{name: "byte_missing", blob: []byte{1, P18Byte}},
		{name: "short_missing_byte", blob: []byte{1, P18Short, 0xAA}},
		{name: "float_missing_bytes", blob: []byte{1, P18Float, 0xAA}},
		{name: "double_missing_bytes", blob: []byte{1, P18Double, 0xAA, 0xBB, 0xCC, 0xDD}},
		{name: "float_array_overrun", blob: []byte{1, P18FloatArray, 0x02, 0xAA}},
		{name: "double_array_overrun", blob: []byte{1, P18DoubleArray, 0x02, 0xAA}},
		// Unterminated count varints: discarding the count-read error in
		// scanFixedArray18, scanBooleanArray18, or readCount18 would
		// accept count 0 and skip the loop.
		{name: "byte_array_unterminated_count", blob: []byte{1, P18ByteArray, 0x80}},
		{name: "boolean_array_unterminated_count", blob: []byte{1, P18BooleanArray, 0x80}},
		{name: "string_array_unterminated_count", blob: []byte{1, P18StringArray, 0x80}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := appendVarint(nil, 1)
			data = append(data, tc.blob...)
			r := NewBufferReader(data)
			if _, err := scanParameters18(r, nil); err == nil {
				t.Fatalf("scanParameters18 accepted truncated value for %s", tc.name)
			}
		})
	}
}

func TestScanNestedValueTruncated(t *testing.T) {
	// Nested collection scanners must propagate element errors instead of
	// accepting a truncated body.
	cases := []struct {
		name string
		blob []byte
	}{
		{name: "compressed_int_array", blob: []byte{1, P18CompressedIntArray, 0x02, 0x80, 0x80}},
		{name: "compressed_long_array", blob: []byte{1, P18CompressedLongArray, 0x01, 0x80}},
		{name: "object_array_element", blob: []byte{1, P18ObjectArray, 0x01, P18Float, 0x00}},
		// The extra zero-width value slot ensures only the key error can
		// reject the entry; swallowing it would let the scan succeed.
		{name: "hashtable_key", blob: []byte{1, P18Hashtable, 0x01, P18Float, 0x00, P18Null}},
		// Only the value scan fails; swallowing it would accept the entry.
		{name: "hashtable_value", blob: []byte{1, P18Hashtable, 0x01, P18Byte, 0xAA, P18Float}},
		{name: "custom_type_array", blob: []byte{1, P18CustomTypeArray, 0x01, P18CustomTypeSlim + 1, 0x05, 0xAA}},
		// Count passes readCount18, then the single string overruns.
		{name: "string_array_element", blob: []byte{1, P18StringArray, 0x01, 0x05, 0xAA}},
		// Key float underruns but the value byte still advances the offset,
		// so only the key error can reject the entry (no progress-guard mask).
		{name: "dict_key_error", blob: []byte{1, P18Dictionary, P18Float, P18Byte, 0x01, 0xAA}},
		// Key byte consumes the only byte; only the value error can reject.
		{name: "dict_value_error", blob: []byte{1, P18Dictionary, P18Byte, P18Float, 0x01, 0xAA}},
		// Inner dictionary value fails; the array wrapper must propagate it.
		// Dict-array count=1, inner entry count=1, key byte present, then
		// the inner Float value is missing.
		{name: "dict_array_inner", blob: []byte{1, P18DictionaryArray, P18Byte, P18Float, 0x01, 0x01, 0xAA}},
		// Inner hashtable value fails; the array wrapper must propagate it.
		{name: "hashtable_array_inner", blob: []byte{1, P18HashtableArray, 0x01, 0x01, P18Byte, 0xAA, P18Float}},
		// Header errors must propagate: count-overrun in each collection
		// scanner, a missing element/type byte, a missing dictionary
		// value-type byte, and an overflowing compressed-int element.
		{name: "object_array_count_overrun", blob: []byte{1, P18ObjectArray, 0x05, 0xAA}},
		{name: "object_array_missing_element", blob: []byte{1, P18ObjectArray, 0x02, P18Byte, 0xAA}},
		{name: "hashtable_count_overrun", blob: []byte{1, P18Hashtable, 0x05, 0xAA}},
		{name: "dict_count_overrun", blob: []byte{1, P18Dictionary, P18Byte, P18Byte, 0x05, 0xAA}},
		{name: "compressed_int_array_overflow", blob: append([]byte{1, P18CompressedIntArray, 0x01}, encodeVarint64(1<<35)...)},
		// Unterminated wrapper counts: discarding the readCount18 error
		// in the array wrappers would accept count 0 and skip the loop.
		{name: "dict_array_unterminated_count", blob: []byte{1, P18DictionaryArray, P18Byte, P18Byte, 0x80}},
		{name: "hashtable_array_unterminated_count", blob: []byte{1, P18HashtableArray, 0x80}},
		// Overflowing count varint (five continuation bytes) followed by
		// the inline type byte: discarding the count error would accept
		// count 0 and succeed after consuming the inline byte.
		{name: "custom_type_array_count_overflow", blob: []byte{1, P18CustomTypeArray, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x05}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := appendVarint(nil, 1)
			data = append(data, tc.blob...)
			r := NewBufferReader(data)
			if _, err := scanParameters18(r, nil); err == nil {
				t.Fatalf("scanParameters18 accepted truncated nested value for %s", tc.name)
			}
		})
	}
}

func TestScanParameters18HugeCount(t *testing.T) {
	// Varint 0xFFFFFFF with almost no payload must be rejected without a
	// huge allocation.
	data := []byte{0xFF, 0xFF, 0xFF, 0x7F}
	r := NewBufferReader(data)
	if _, err := scanParameters18(r, nil); err == nil {
		t.Fatal("scanParameters18 returned nil error for huge count")
	}
}

// TestScanParameters18DepthLimit verifies that deeply nested values are
// rejected: a crafted ObjectArray chain costs two wire bytes per level, so
// an unbounded recursive scan could exhaust the goroutine stack.
func TestScanParameters18DepthLimit(t *testing.T) {
	buildChain := func(levels int) []byte {
		data := appendVarint(nil, 1)
		data = append(data, 1, P18ObjectArray)
		for i := 0; i < levels; i++ {
			data = append(data, 0x01, P18ObjectArray)
		}
		data = append(data, 0x01, P18Byte, 0x42)
		return data
	}

	r := NewBufferReader(buildChain(200))
	if _, err := scanParameters18(r, nil); err == nil {
		t.Fatal("scanParameters18 accepted a 200-deep nested ObjectArray chain")
	}

	// Exact boundary: the leaf Byte sits at depth levels+1, so 127 levels
	// land at depth 128 (accepted) and 128 levels at depth 129 (rejected).
	r = NewBufferReader(buildChain(127))
	if _, err := scanParameters18(r, nil); err != nil {
		t.Fatalf("scanParameters18 rejected the at-limit 127-level chain: %v", err)
	}
	r = NewBufferReader(buildChain(128))
	if _, err := scanParameters18(r, nil); err == nil {
		t.Fatal("scanParameters18 accepted the over-limit 128-level chain")
	}

	// Moderately nested values stay accepted.
	r = NewBufferReader(buildChain(32))
	params, err := scanParameters18(r, nil)
	if err != nil {
		t.Fatalf("scanParameters18 rejected a 32-deep chain: %v", err)
	}
	if len(params) != 1 {
		t.Fatalf("len(params) = %d, want 1", len(params))
	}
}

// TestScanParameters18DepthLimitNested rewrites the depth bound through the
// hashtable-value and dictionary-value hops: dropping depth+1 on either hop
// must let a 200-deep chain through and go red here.
func TestScanParameters18DepthLimitNested(t *testing.T) {
	// Hashtable chain: each level is count=1, keyType=Byte key=0x01,
	// valueType=Hashtable with the next level as the value. The innermost
	// value is a plain Byte.
	buildHashtableChain := func(levels int) []byte {
		data := appendVarint(nil, 1)
		data = append(data, 1, P18Hashtable)
		for i := 0; i < levels; i++ {
			data = append(data, 0x01, P18Byte, 0x01, P18Hashtable)
		}
		data = append(data, 0x01, P18Byte, 0x01, P18Byte, 0x42)
		return data
	}

	// Dictionary chain: the outermost dictionary declares
	// keyType=Byte/valueType=Dictionary; each nested value carries its own
	// keyType/valueType header. The innermost value is a plain Byte.
	buildDictChain := func(levels int) []byte {
		data := appendVarint(nil, 1)
		data = append(data, 1, P18Dictionary, P18Byte, P18Dictionary, 0x01, 0x01)
		for i := 0; i < levels; i++ {
			data = append(data, P18Byte, P18Dictionary, 0x01, 0x01)
		}
		data = append(data, P18Byte, P18Byte, 0x01, 0x01, 0x42)
		return data
	}

	// Hashtable-as-key chain: depth increments only at the key hop.
	buildHashtableKeyChain := func(levels int) []byte {
		data := appendVarint(nil, 1)
		data = append(data, 1, P18Hashtable)
		for i := 0; i < levels; i++ {
			data = append(data, 0x01, P18Hashtable)
		}
		data = append(data, 0x01, P18Byte, 0x01, P18Byte, 0x42)
		for i := 0; i < levels; i++ {
			data = append(data, P18Byte, 0x42)
		}
		return data
	}

	// Dictionary-as-key chain: depth increments only at the key hop.
	buildDictKeyChain := func(levels int) []byte {
		data := appendVarint(nil, 1)
		data = append(data, 1, P18Dictionary, P18Dictionary, P18Byte, 0x01)
		for i := 0; i < levels; i++ {
			data = append(data, P18Dictionary, P18Byte, 0x01)
		}
		data = append(data, P18Byte, P18Byte, 0x01, 0x01, 0x42)
		for i := 0; i <= levels; i++ {
			data = append(data, 0x42)
		}
		return data
	}

	// Unknown-typed dictionary value chain: the inline type passthrough
	// forwards the incremented depth to each nested dictionary.
	buildUnknownChain := func(levels int) []byte {
		data := appendVarint(nil, 1)
		data = append(data, 1, P18Dictionary, P18Byte, P18Unknown, 0x01, 0x01)
		for i := 0; i < levels; i++ {
			data = append(data, P18Dictionary, P18Byte, P18Unknown, 0x01, 0x01)
		}
		data = append(data, P18Byte, 0x42)
		return data
	}

	// DictionaryArray chain: two increments per level (array hop plus
	// dictionary value hop), so 100 levels exceed the bound only when
	// both increments happen.
	buildDictArrayChain := func(levels int) []byte {
		data := appendVarint(nil, 1)
		data = append(data, 1, P18DictionaryArray, P18Byte, P18DictionaryArray, 0x01, 0x01, 0x01)
		for i := 0; i < levels; i++ {
			data = append(data, P18Byte, P18DictionaryArray, 0x01, 0x01, 0x01)
		}
		data = append(data, P18Byte, P18Byte, 0x01, 0x01, 0x01, 0x42)
		return data
	}

	// HashtableArray chain: two increments per level (array hop plus
	// hashtable value hop).
	buildHashtableArrayChain := func(levels int) []byte {
		data := appendVarint(nil, 1)
		data = append(data, 1, P18HashtableArray)
		for i := 0; i < levels; i++ {
			data = append(data, 0x01, 0x01, P18Byte, 0x01, P18HashtableArray)
		}
		data = append(data, 0x01, 0x01, P18Byte, 0x01, P18Byte, 0x42)
		return data
	}

	cases := []struct {
		name   string
		build  func(int) []byte
		levels int
	}{
		{name: "hashtable_value_chain", build: buildHashtableChain, levels: 200},
		{name: "dictionary_value_chain", build: buildDictChain, levels: 200},
		{name: "hashtable_key_chain", build: buildHashtableKeyChain, levels: 200},
		{name: "dictionary_key_chain", build: buildDictKeyChain, levels: 200},
		{name: "dictionary_unknown_chain", build: buildUnknownChain, levels: 200},
		{name: "dictionary_array_chain", build: buildDictArrayChain, levels: 100},
		{name: "hashtable_array_chain", build: buildHashtableArrayChain, levels: 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewBufferReader(tc.build(tc.levels))
			if _, err := scanParameters18(r, nil); err == nil {
				t.Fatalf("scanParameters18 accepted a %d-deep %s chain", tc.levels, tc.name)
			}
			// A shallow chain stays accepted and consumes the whole table.
			data := tc.build(32)
			r = NewBufferReader(data)
			if _, err := scanParameters18(r, nil); err != nil {
				t.Fatalf("scanParameters18 rejected a 32-deep %s chain: %v", tc.name, err)
			}
			if got := r.Offset(); got != len(data) {
				t.Fatalf("scanner offset = %d, want %d", got, len(data))
			}
		})
	}

	// Exact hop boundaries: the accept level scans cleanly, one level
	// deeper the depth bound rejects. A hop threading depth+2 would
	// reject the accept level while still passing the 200/32 checks.
	for _, tc := range []struct {
		name   string
		build  func(int) []byte
		accept int
		trunc  int
	}{
		{name: "hashtable_value", build: buildHashtableChain, accept: 127, trunc: 128},
		{name: "dictionary_value", build: buildDictChain, accept: 126, trunc: 127},
		{name: "hashtable_key", build: buildHashtableKeyChain, accept: 127, trunc: 128},
		{name: "dictionary_key", build: buildDictKeyChain, accept: 126, trunc: 127},
		{name: "dictionary_unknown", build: buildUnknownChain, accept: 127, trunc: 128},
		{name: "dictionary_array", build: buildDictArrayChain, accept: 62, trunc: 63},
		{name: "hashtable_array", build: buildHashtableArrayChain, accept: 63, trunc: 64},
	} {
		if _, err := scanParameters18(NewBufferReader(tc.build(tc.accept)), nil); err != nil {
			t.Fatalf("%s: scanner rejected the %d-level accept-boundary chain: %v", tc.name, tc.accept, err)
		}
		if _, err := scanParameters18(NewBufferReader(tc.build(tc.trunc)), nil); err == nil {
			t.Fatalf("%s: scanner accepted the %d-level trunc-boundary chain", tc.name, tc.trunc)
		}
	}
}

func TestScanParameter18Unsupported(t *testing.T) {
	for _, kind := range []byte{99, 127} {
		r := NewBufferReader(make([]byte, 8))
		if err := scanParameter18(r, kind, 0); err == nil || !strings.Contains(err.Error(), "unsupported") {
			t.Fatalf("scanParameter18(kind=%d) err = %v, want unsupported error", kind, err)
		}
	}
}

// TestScanParameters18ExactFitBoundaries verifies that counts exactly equal
// to the remaining bytes are accepted (the guards reject only strictly
// greater counts), for each bounded collection scanner as the sole (last)
// parameter, where no trailing bytes inflate Remaining.
func TestScanParameters18ExactFitBoundaries(t *testing.T) {
	cases := []struct {
		name string
		blob []byte
	}{
		// CompressedIntArray count=2, two 1-byte varints fill the buffer.
		{name: "read_count_exact", blob: []byte{1, P18CompressedIntArray, 0x02, 0x02, 0x04}},
		// ByteArray count=3, three payload bytes fill the buffer.
		{name: "fixed_array_exact", blob: []byte{1, P18ByteArray, 0x03, 0xAA, 0xBB, 0xCC}},
		// BooleanArray count=8 packs into exactly one byte.
		{name: "boolean_array_exact", blob: []byte{1, P18BooleanArray, 0x08, 0xFF}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := appendVarint(nil, 1)
			data = append(data, tc.blob...)
			r := NewBufferReader(data)
			params, err := scanParameters18(r, nil)
			if err != nil {
				t.Fatalf("scanParameters18 rejected exact-fit value: %v", err)
			}
			if len(params) != 1 {
				t.Fatalf("len(params) = %d, want 1", len(params))
			}
			if got := r.Offset(); got != len(data) {
				t.Fatalf("scanner offset = %d, want %d", got, len(data))
			}
		})
	}
}

func TestScanParameters18MaxParametersBound(t *testing.T) {
	// Literal 4096/4097 (not the maxParameters constant) so raising the
	// constant itself is caught: the documented cap is exactly 4096.
	const wantMax = 4096
	count := wantMax + 1
	data := appendVarint(nil, uint32(count))
	// Enough bytes to satisfy the remaining/2 bound; only the hard cap can
	// reject this table.
	data = append(data, make([]byte, count*2)...)

	r := NewBufferReader(data)
	if _, err := scanParameters18(r, nil); err == nil {
		t.Fatal("scanParameters18 accepted a table above the 4096 cap")
	}

	// Exactly 4096 zero-width entries must still be accepted.
	data = appendVarint(nil, wantMax)
	for i := 0; i < wantMax; i++ {
		data = append(data, byte(i), P18IntZero)
	}
	r = NewBufferReader(data)
	params, err := scanParameters18(r, nil)
	if err != nil {
		t.Fatalf("scanParameters18 rejected exactly 4096 entries: %v", err)
	}
	if len(params) != wantMax {
		t.Fatalf("len(params) = %d, want %d", len(params), wantMax)
	}
	if got := r.Offset(); got != len(data) {
		t.Fatalf("scanner offset = %d, want %d", got, len(data))
	}
}

func TestScanParameters18ZeroProgressDictionary(t *testing.T) {
	// Zero-width key and value types must not let a crafted count spin
	// without consuming bytes.
	const count = 1000
	data := []byte{1, 1, P18Dictionary, P18BooleanTrue, P18BooleanTrue}
	data = appendVarint(data, count)
	data = append(data, make([]byte, count)...) // satisfy the remaining bound

	r := NewBufferReader(data)
	if _, err := scanParameters18(r, nil); err == nil {
		t.Fatal("scanParameters18 accepted a zero-progress dictionary")
	}
}

func TestScanParameters18ErrorContext(t *testing.T) {
	// Entry errors must identify the failing parameter while preserving the
	// underflow sentinel, so debug logs can localize a malformed table.
	data := []byte{2, 7, P18IntZero, 9, P18String, 50, 'a', 'b'}
	_, err := scanParameters18(NewBufferReader(data), nil)
	if !errors.Is(err, ErrBufferUnderflow) {
		t.Fatalf("err = %v, want ErrBufferUnderflow", err)
	}
	if got, want := err.Error(), "parameter 1 id=9 kind=7: buffer underflow: not enough data to read"; got != want {
		t.Fatalf("err = %q, want exact %q", got, want)
	}

	// A dangling ID (kind byte missing) is wrapped with the parameter index
	// and ID, preserving the sentinel.
	dangling := []byte{2, 7, P18Byte, 0x00, 9}
	_, err = scanParameters18(NewBufferReader(dangling), nil)
	if !errors.Is(err, ErrBufferUnderflow) {
		t.Fatalf("dangling err = %v, want ErrBufferUnderflow", err)
	}
	if got, want := err.Error(), "parameter 1 id=9: buffer underflow: not enough data to read"; got != want {
		t.Fatalf("dangling err = %q, want exact %q", got, want)
	}

	// A missing parameter ID (EOF before the second entry's ID byte) is
	// wrapped with just the parameter index. The first entry is a
	// 4-byte string so the count guard (2*count <= remaining) passes.
	missingID := []byte{2, 7, P18String, 0x01, 'a'}
	_, err = scanParameters18(NewBufferReader(missingID), nil)
	if !errors.Is(err, ErrBufferUnderflow) {
		t.Fatalf("missing-id err = %v, want ErrBufferUnderflow", err)
	}
	if got, want := err.Error(), "parameter 1: buffer underflow: not enough data to read"; got != want {
		t.Fatalf("missing-id err = %q, want exact %q", got, want)
	}

	// Count-bound rejections must report the count (and remaining bytes) so a
	// crafted huge count is distinguishable from a truncated value.
	big := appendVarint(nil, 5000)
	big = append(big, make([]byte, 11000)...)
	_, err = scanParameters18(NewBufferReader(big), nil)
	if !errors.Is(err, ErrBufferUnderflow) {
		t.Fatalf("count err = %v, want ErrBufferUnderflow", err)
	}
	if got, want := err.Error(), "buffer underflow: not enough data to read: invalid parameter count 5000 with 11000 bytes remaining"; got != want {
		t.Fatalf("count err = %q, want exact %q", got, want)
	}
}

func TestScanParameters18GrowsGeometrically(t *testing.T) {
	// A count just past current capacity must grow geometrically, not with an
	// exact-fit allocation that a following slightly larger packet replaces
	// again on the next parse.
	data := []byte{17}
	for i := 0; i < 17; i++ {
		data = append(data, byte(i), P18IntZero)
	}
	dst := make(Parameters, 0, 16)
	got, err := scanParameters18(NewBufferReader(data), dst)
	if err != nil {
		t.Fatalf("scanParameters18: %v", err)
	}
	if len(got) != 17 {
		t.Fatalf("len = %d, want 17", len(got))
	}
	if cap(got) < 32 {
		t.Fatalf("cap = %d, want geometric growth to at least 32", cap(got))
	}
}

// TestScanParameters18RejectsSliceValuedKeys verifies that a dictionary or
// hashtable whose key type decodes to an unhashable slice value fails the
// scan instead of being accepted for a later Value() decode.
func TestScanParameters18RejectsSliceValuedKeys(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{
			name: "dictionary_bytearray_key",
			data: append(appendVarint(nil, 1), 1, P18Dictionary, P18ByteArray, P18Byte, 0x01, 0x01, 'A', 0x42),
		},
		{
			name: "dictionary_unknown_resolves_bytearray_key",
			data: append(appendVarint(nil, 1), 1, P18Dictionary, P18Unknown, P18Byte, 0x01, P18ByteArray, 0x01, 'A', 0x42),
		},
		{
			name: "dictionary_array_bytearray_key",
			data: append(appendVarint(nil, 1), 1, P18DictionaryArray, P18ByteArray, P18Byte, 0x01, 0x01, 0x01, 'A', 0x42),
		},
		{
			name: "hashtable_bytearray_key",
			data: append(appendVarint(nil, 1), 1, P18Hashtable, 0x01, P18ByteArray, 0x01, 'A', P18Byte, 0x42),
		},
		{
			name: "hashtable_slim_custom_key",
			data: append(appendVarint(nil, 1), 1, P18Hashtable, 0x01, 200, 0x01, 'A', P18Byte, 0x42),
		},
		{
			name: "dictionary_slim128_key",
			data: append(appendVarint(nil, 1), 1, P18Dictionary, P18CustomTypeSlim, P18Byte, 0x01, 0x01, 'A', 0x42),
		},
		{
			name: "hashtable_slim128_key",
			data: append(appendVarint(nil, 1), 1, P18Hashtable, 0x01, P18CustomTypeSlim, 0x01, 'A', P18Byte, 0x42),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewBufferReader(tc.data)
			if _, err := scanParameters18(r, nil); err == nil || !strings.Contains(err.Error(), "non-scalar") {
				t.Fatalf("scanParameters18 err = %v, want non-scalar key error", err)
			}
		})
	}

	// Every remaining slice-valued kind must also reject as a dictionary
	// key, so deleting any single kind from the rejection list fails.
	t.Run("dictionary_all_slice_valued_key_kinds", func(t *testing.T) {
		kinds := []byte{
			P18Custom, P18ObjectArray, P18Array, P18BooleanArray,
			P18ShortArray, P18FloatArray, P18DoubleArray, P18StringArray,
			P18CompressedIntArray, P18CompressedLongArray,
			P18CustomTypeArray, P18DictionaryArray, P18HashtableArray,
		}
		for _, kind := range kinds {
			data := append(appendVarint(nil, 1), 1, P18Dictionary, kind, P18Byte, 0x01, 0x01, 'A', 0x42)
			if _, err := scanParameters18(NewBufferReader(data), nil); err == nil || !strings.Contains(err.Error(), "non-scalar") {
				t.Fatalf("kind %d: scanParameters18 err = %v, want non-scalar key error", kind, err)
			}
		}
	})
}

// TestDeserializeDictSkipsNonHashableKeys verifies that a dictionary or
// hashtable entry whose decoded key is an unhashable slice is skipped
// instead of panicking on map insertion.
func TestDeserializeDictSkipsNonHashableKeys(t *testing.T) {
	t.Run("dictionary_bytearray_key_skipped", func(t *testing.T) {
		// keyType=ByteArray, valueType=Byte, size=1, key=[0x41], value=0x42.
		data := []byte{P18ByteArray, P18Byte, 0x01, 0x01, 'A', 0x42}
		dict := deserializeDictionary18(NewBufferReader(data), 0)
		if len(dict) != 0 {
			t.Fatalf("dict = %v, want empty (slice key skipped)", dict)
		}
	})

	t.Run("hashtable_bytearray_key_skipped", func(t *testing.T) {
		// size=1, keyType=ByteArray key=[0x41], valueType=Byte value=0x42.
		data := []byte{0x01, P18ByteArray, 0x01, 'A', P18Byte, 0x42}
		dict := deserializeHashtable18(NewBufferReader(data), 0)
		if len(dict) != 0 {
			t.Fatalf("dict = %v, want empty (slice key skipped)", dict)
		}
	})

	t.Run("dictionary_slim_custom_key_skipped", func(t *testing.T) {
		// keyType=200 (slim custom) decodes to a map value: length=1
		// payload 'A', valueType=Byte value=0x42, size=1.
		data := []byte{200, P18Byte, 0x01, 0x01, 'A', 0x42}
		dict := deserializeDictionary18(NewBufferReader(data), 0)
		if len(dict) != 0 {
			t.Fatalf("dict = %v, want empty (map key skipped)", dict)
		}
	})

	t.Run("dictionary_null_key_skipped", func(t *testing.T) {
		// keyType=Null decodes to a nil key (zero wire bytes): the entry
		// must be skipped, not inserted (reflect.TypeOf(nil) would panic
		// without the nil guard).
		data := []byte{P18Null, P18Byte, 0x01, 0x42}
		dict := deserializeDictionary18(NewBufferReader(data), 0)
		if len(dict) != 0 {
			t.Fatalf("dict = %v, want empty (nil key skipped)", dict)
		}
	})

	t.Run("hashtable_null_key_skipped", func(t *testing.T) {
		// size=1, keyType=Null key=nil, valueType=Byte value=0x42.
		data := []byte{0x01, P18Null, P18Byte, 0x42}
		dict := deserializeHashtable18(NewBufferReader(data), 0)
		if len(dict) != 0 {
			t.Fatalf("dict = %v, want empty (nil key skipped)", dict)
		}
	})

	t.Run("dictionary_string_key_kept", func(t *testing.T) {
		// Positive control: a scalar string key still lands in the map.
		data := []byte{P18String, P18Byte, 0x01, 0x01, 'k', 0x42}
		dict := deserializeDictionary18(NewBufferReader(data), 0)
		if got, ok := dict["k"]; !ok || got != byte(0x42) {
			t.Fatalf("dict = %v, want k=0x42", dict)
		}
	})
}
