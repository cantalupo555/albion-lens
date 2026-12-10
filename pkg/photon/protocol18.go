package photon

import (
	"fmt"
	"reflect"
)

// Protocol18 type codes (from Protocol18Type.cs)
const (
	P18Unknown             = 0
	P18Boolean             = 2
	P18Byte                = 3
	P18Short               = 4
	P18Float               = 5
	P18Double              = 6
	P18String              = 7
	P18Null                = 8
	P18CompressedInt       = 9
	P18CompressedLong      = 10
	P18Int1                = 11
	P18Int1Negative        = 12
	P18Int2                = 13
	P18Int2Negative        = 14
	P18Long1               = 15
	P18Long1Negative       = 16
	P18Long2               = 17
	P18Long2Negative       = 18
	P18Custom              = 19
	P18Dictionary          = 20
	P18Hashtable           = 21
	P18ObjectArray         = 23
	P18OperationRequest    = 24
	P18OperationResponse   = 25
	P18EventData           = 26
	P18BooleanFalse        = 27
	P18BooleanTrue         = 28
	P18ShortZero           = 29
	P18IntZero             = 30
	P18LongZero            = 31
	P18FloatZero           = 32
	P18DoubleZero          = 33
	P18ByteZero            = 34
	P18Array               = 64
	P18BooleanArray        = 66
	P18ByteArray           = 67
	P18ShortArray          = 68
	P18FloatArray          = 69
	P18DoubleArray         = 70
	P18StringArray         = 71
	P18CompressedIntArray  = 73
	P18CompressedLongArray = 74
	P18CustomTypeArray     = 83
	P18DictionaryArray     = 84
	P18HashtableArray      = 85
	P18CustomTypeSlim      = 128
)

// maxParameters bounds the parameter table so a malformed varint cannot
// trigger an unbounded parameter-slice allocation. Real Albion captures stay
// well below 100 parameters; the cap leaves room for protocol growth while
// keeping a crafted frame bounded.
const maxParameters = 4096

// maxScanDepth bounds nested collection scanning. Each nesting level costs
// only a few wire bytes (an ObjectArray level is a count varint plus an
// element type byte), so a crafted multi-megabyte fragment could otherwise
// drive millions of recursive calls and overflow the goroutine stack. Real
// parameter values nest only a few levels deep.
const maxScanDepth = 128

// scanParameters18 scans a Protocol18 parameter table into dst without
// materializing values. The Blob of each parameter is an exact view into the
// reader data and can be decoded later with deserialize18. A malformed table
// or one nesting deeper than maxScanDepth fails the scan with an error; the
// failing parameter's Blob is then not captured.
func scanParameters18(r *BufferReader, dst Parameters) (Parameters, error) {
	count, err := r.ReadVarint32()
	if err != nil {
		return nil, err
	}
	// Each entry needs at least a key byte and a type byte.
	if count > maxParameters || int(count)*2 > r.Remaining() {
		return nil, fmt.Errorf("%w: invalid parameter count %d with %d bytes remaining", ErrBufferUnderflow, count, r.Remaining())
	}

	if cap(dst) < int(count) {
		// Grow geometrically so a slightly larger following packet reuses
		// this backing slice instead of allocating an exact fit each time.
		newCap := 2 * cap(dst)
		if newCap < int(count) {
			newCap = int(count)
		}
		dst = make(Parameters, count, newCap)
	} else {
		// Pooled buffers are cleared by releaseParameters before they are
		// returned, so reuse does not need a second full-capacity clear.
		dst = dst[:count]
	}

	for i := 0; i < int(count); i++ {
		id, err := r.ReadByte()
		if err != nil {
			return dst[:i], fmt.Errorf("parameter %d: %w", i, err)
		}
		kind, err := r.ReadByte()
		if err != nil {
			return dst[:i], fmt.Errorf("parameter %d id=%d: %w", i, id, err)
		}
		dst[i].ID = id
		dst[i].Kind = kind

		start := r.Offset()
		if err := scanParameter18(r, kind, 0); err != nil {
			return dst[:i+1], fmt.Errorf("parameter %d id=%d kind=%d: %w", i, id, kind, err)
		}
		dst[i].Blob = r.Slice(start, r.Offset())
	}

	return dst[:count], nil
}

// scanParameter18 advances the reader over one parameter value without
// materializing it. It must consume exactly the bytes deserialize18 consumes.
func scanParameter18(r *BufferReader, kind byte, depth int) error {
	if depth > maxScanDepth {
		return fmt.Errorf("parameter nesting exceeds depth %d", maxScanDepth)
	}
	if kind >= P18CustomTypeSlim {
		return scanSized18(r)
	}

	switch kind {
	case P18Boolean, P18Byte, P18Int1, P18Int1Negative, P18Long1, P18Long1Negative:
		return r.Skip(1)
	case P18Short, P18Int2, P18Int2Negative, P18Long2, P18Long2Negative:
		return r.Skip(2)
	case P18Float:
		return r.Skip(4)
	case P18Double:
		return r.Skip(8)
	case P18String:
		return scanSized18(r)
	case P18Null, P18Unknown,
		P18BooleanFalse, P18BooleanTrue,
		P18ShortZero, P18IntZero, P18LongZero,
		P18FloatZero, P18DoubleZero, P18ByteZero:
		return nil
	case P18CompressedInt:
		_, err := r.ReadVarint32()
		return err
	case P18CompressedLong:
		_, err := r.ReadVarint64()
		return err
	case P18Custom:
		if _, err := r.ReadByte(); err != nil {
			return err
		}
		return scanSized18(r)
	case P18Dictionary:
		keyType, err := r.ReadByte()
		if err != nil {
			return err
		}
		valueType, err := r.ReadByte()
		if err != nil {
			return err
		}
		return scanDictEntries18(r, keyType, valueType, depth)
	case P18Hashtable:
		return scanHashtable18(r, depth)
	case P18ObjectArray, P18Array:
		return scanObjectArray18(r, depth)
	case P18BooleanArray:
		return scanBooleanArray18(r)
	case P18ByteArray:
		return scanFixedArray18(r, 1)
	case P18ShortArray:
		return scanFixedArray18(r, 2)
	case P18FloatArray:
		return scanFixedArray18(r, 4)
	case P18DoubleArray:
		return scanFixedArray18(r, 8)
	case P18StringArray:
		return scanStringArray18(r)
	case P18CompressedIntArray:
		return scanCompressedIntArray18(r)
	case P18CompressedLongArray:
		return scanCompressedLongArray18(r)
	case P18CustomTypeArray:
		return scanCustomTypeArray18(r)
	case P18DictionaryArray:
		return scanDictionaryArray18(r, depth)
	case P18HashtableArray:
		return scanHashtableArray18(r, depth)
	default:
		return fmt.Errorf("unsupported Protocol18 type %d", kind)
	}
}

// scanSized18 skips a varint-length-prefixed byte payload.
func scanSized18(r *BufferReader) error {
	size, err := r.ReadVarint32()
	if err != nil {
		return err
	}
	if uint64(size) > uint64(r.Remaining()) {
		return ErrBufferUnderflow
	}
	return r.Skip(int(size))
}

// readCount18 reads a count and rejects counts larger than the remaining
// bytes. It is the conservative bound shared by variable-length collections.
func readCount18(r *BufferReader) (uint32, error) {
	count, err := r.ReadVarint32()
	if err != nil {
		return 0, err
	}
	if count > uint32(r.Remaining()) {
		return 0, ErrBufferUnderflow
	}
	return count, nil
}

// scanFixedArray18 skips a count followed by count fixed-size elements.
func scanFixedArray18(r *BufferReader, elemSize int) error {
	count, err := r.ReadVarint32()
	if err != nil {
		return err
	}
	if uint64(count)*uint64(elemSize) > uint64(r.Remaining()) {
		return ErrBufferUnderflow
	}
	return r.Skip(int(count) * elemSize)
}

func scanBooleanArray18(r *BufferReader) error {
	count, err := r.ReadVarint32()
	if err != nil {
		return err
	}
	packed := (uint64(count) + 7) / 8
	if packed > uint64(r.Remaining()) {
		return ErrBufferUnderflow
	}
	return r.Skip(int(packed))
}

func scanStringArray18(r *BufferReader) error {
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	for i := uint32(0); i < count; i++ {
		if err := scanSized18(r); err != nil {
			return err
		}
	}
	return nil
}

func scanCompressedIntArray18(r *BufferReader) error {
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	for i := uint32(0); i < count; i++ {
		if _, err := r.ReadVarint32(); err != nil {
			return err
		}
	}
	return nil
}

func scanCompressedLongArray18(r *BufferReader) error {
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	for i := uint32(0); i < count; i++ {
		if _, err := r.ReadVarint64(); err != nil {
			return err
		}
	}
	return nil
}

func scanObjectArray18(r *BufferReader, depth int) error {
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	for i := uint32(0); i < count; i++ {
		elemType, err := r.ReadByte()
		if err != nil {
			return err
		}
		if err := scanParameter18(r, elemType, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func scanHashtable18(r *BufferReader, depth int) error {
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	for i := uint32(0); i < count; i++ {
		keyType, err := r.ReadByte()
		if err != nil {
			return err
		}
		if isNonScalarKind(keyType) {
			return fmt.Errorf("non-scalar hashtable key type %d", keyType)
		}
		if err := scanParameter18(r, keyType, depth+1); err != nil {
			return err
		}
		valueType, err := r.ReadByte()
		if err != nil {
			return err
		}
		if err := scanParameter18(r, valueType, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func scanDictEntries18(r *BufferReader, keyType, valueType byte, depth int) error {
	if keyType != P18Unknown && isNonScalarKind(keyType) {
		return fmt.Errorf("non-scalar dictionary key type %d", keyType)
	}
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	for i := uint32(0); i < count; i++ {
		start := r.Offset()
		if err := scanTypedKey18(r, keyType, depth+1); err != nil {
			return err
		}
		if err := scanTypedValue18(r, valueType, depth+1); err != nil {
			return err
		}
		// Zero-width key/value types (for example BooleanTrue) would let a
		// crafted count spin without consuming bytes. Reject that progress
		// trap instead of stalling the capture goroutine.
		if r.Offset() == start {
			return fmt.Errorf("dictionary entry consumed no bytes")
		}
	}
	return nil
}

// scanTypedKey18 scans one dictionary key, resolving an Unknown kind from
// the wire and rejecting a resolved non-scalar kind before consuming its
// value bytes.
func scanTypedKey18(r *BufferReader, kind byte, depth int) error {
	if kind == P18Unknown {
		actual, err := r.ReadByte()
		if err != nil {
			return err
		}
		kind = actual
	}
	if isNonScalarKind(kind) {
		return fmt.Errorf("non-scalar dictionary key type %d", kind)
	}
	return scanParameter18(r, kind, depth)
}

func scanTypedValue18(r *BufferReader, kind byte, depth int) error {
	if kind == P18Unknown {
		actual, err := r.ReadByte()
		if err != nil {
			return err
		}
		return scanParameter18(r, actual, depth)
	}
	return scanParameter18(r, kind, depth)
}

func scanDictionaryArray18(r *BufferReader, depth int) error {
	keyType, err := r.ReadByte()
	if err != nil {
		return err
	}
	valueType, err := r.ReadByte()
	if err != nil {
		return err
	}
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	for i := uint32(0); i < count; i++ {
		if err := scanDictEntries18(r, keyType, valueType, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func scanHashtableArray18(r *BufferReader, depth int) error {
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	for i := uint32(0); i < count; i++ {
		if err := scanHashtable18(r, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func scanCustomTypeArray18(r *BufferReader) error {
	count, err := readCount18(r)
	if err != nil {
		return err
	}
	if _, err := r.ReadByte(); err != nil { // inline type code
		return err
	}
	for i := uint32(0); i < count; i++ {
		if err := scanSized18(r); err != nil {
			return err
		}
	}
	return nil
}

// deserialize18 dispatches based on Protocol18 type code.
func deserialize18(r *BufferReader, typeCode byte) interface{} {
	return deserialize18Depth(r, typeCode, 0)
}

// deserialize18Depth is deserialize18 with a nesting bound mirroring the
// scanner's: decoders reached without a prior scan (Parameter.Value, the
// operation-response debug value) must not recurse unbounded on crafted
// input and overflow the goroutine stack.
func deserialize18Depth(r *BufferReader, typeCode byte, depth int) interface{} {
	if depth > maxScanDepth {
		return nil
	}
	if typeCode >= P18CustomTypeSlim {
		return deserializeCustomType18(r, typeCode)
	}

	switch typeCode {
	case P18Boolean:
		val, _ := r.ReadByte()
		return val != 0

	case P18Byte, P18ByteZero:
		if typeCode == P18ByteZero {
			return byte(0)
		}
		val, _ := r.ReadByte()
		return val

	case P18Short:
		val, _ := r.ReadInt16LE()
		return val

	case P18Float:
		val, _ := r.ReadFloat32LE()
		return val

	case P18Double:
		val, _ := r.ReadFloat64LE()
		return val

	case P18String:
		return readString18(r)

	case P18Null, P18Unknown:
		return nil

	case P18CompressedInt:
		raw, _ := r.ReadVarint32()
		return DecodeZigZag32(raw)

	case P18CompressedLong:
		raw, _ := r.ReadVarint64()
		return DecodeZigZag64(raw)

	case P18Int1:
		val, _ := r.ReadByte()
		return int32(val)

	case P18Int1Negative:
		val, _ := r.ReadByte()
		return -int32(val)

	case P18Int2:
		val, _ := r.ReadUint16LE()
		return int32(val)

	case P18Int2Negative:
		val, _ := r.ReadUint16LE()
		return -int32(val)

	case P18Long1:
		val, _ := r.ReadByte()
		return int64(val)

	case P18Long1Negative:
		val, _ := r.ReadByte()
		return -int64(val)

	case P18Long2:
		val, _ := r.ReadUint16LE()
		return int64(val)

	case P18Long2Negative:
		val, _ := r.ReadUint16LE()
		return -int64(val)

	case P18Dictionary:
		return deserializeDictionary18(r, depth)

	case P18Hashtable:
		return deserializeHashtable18(r, depth)

	case P18ObjectArray, P18Array:
		return deserializeObjectArray18(r, depth)

	case P18CustomTypeArray:
		return deserializeCustomTypeArray18(r)

	case P18DictionaryArray:
		return deserializeDictionaryArray18(r, depth)

	case P18HashtableArray:
		return deserializeHashtableArray18(r, depth)

	case P18BooleanFalse:
		return false

	case P18BooleanTrue:
		return true

	case P18ShortZero:
		return int16(0)

	case P18IntZero:
		return int32(0)

	case P18LongZero:
		return int64(0)

	case P18FloatZero:
		return float32(0)

	case P18DoubleZero:
		return float64(0)

	case P18ByteArray:
		return deserializeByteArray18(r)

	case P18ShortArray:
		return deserializeShortArray18(r)

	case P18FloatArray:
		return deserializeFloatArray18(r)

	case P18DoubleArray:
		return deserializeDoubleArray18(r)

	case P18StringArray:
		return deserializeStringArray18(r)

	case P18CompressedIntArray:
		return deserializeCompressedIntArray18(r)

	case P18CompressedLongArray:
		return deserializeCompressedLongArray18(r)

	case P18BooleanArray:
		return deserializeBooleanArray18(r)

	case P18Custom:
		return deserializeCustomType18(r, 0)

	default:
		return nil
	}
}

func readString18(r *BufferReader) string {
	strLen, err := r.ReadVarint32()
	if err != nil || strLen == 0 {
		return ""
	}
	if strLen > uint32(r.Remaining()) {
		_ = r.Skip(r.Remaining())
		return ""
	}
	b, err := r.ReadBytes(int(strLen))
	if err != nil {
		return ""
	}
	return string(b)
}

// isHashableKey reports whether a decoded dictionary/hashtable key can be
// used as a Go map key. Slice and map key types decode to unhashable values
// ([]byte, maps, ...) whose insertion would panic; such entries are skipped
// in decode instead of crashing the caller.
func isHashableKey(key interface{}) bool {
	return key != nil && reflect.TypeOf(key).Comparable()
}

// isNonScalarKind reports whether a Protocol18 kind decodes to an
// unhashable slice/sized value, so it can never be a dictionary or
// hashtable key. The scanner rejects such key kinds outright: accepting
// them would let a later Value() decode insert an unhashable key and
// panic on the capture path. Dictionary/Hashtable kinds are exempt: they
// decode to maps, which the decoder guard skips via isHashableKey, and
// the scanner must still walk them to enforce the nesting depth bound at
// key hops.
func isNonScalarKind(kind byte) bool {
	if kind >= P18CustomTypeSlim {
		return true
	}
	switch kind {
	case P18Custom, P18ObjectArray, P18Array,
		P18BooleanArray, P18ByteArray, P18ShortArray, P18FloatArray,
		P18DoubleArray, P18StringArray, P18CompressedIntArray,
		P18CompressedLongArray, P18CustomTypeArray, P18DictionaryArray,
		P18HashtableArray:
		return true
	}
	return false
}

func deserializeDictionary18(r *BufferReader, depth int) map[interface{}]interface{} {
	if r.Remaining() < 2 {
		return nil
	}
	keyType, _ := r.ReadByte()
	valueType, _ := r.ReadByte()
	return deserializeDictEntries18(r, keyType, valueType, depth)
}

func deserializeDictEntries18(r *BufferReader, keyType, valueType byte, depth int) map[interface{}]interface{} {
	size, err := r.ReadVarint32()
	if err != nil || size == 0 || size > uint32(r.Remaining()) {
		return make(map[interface{}]interface{})
	}

	// Cap the hint: size is bounded only by remaining bytes (padding
	// included), so a hint-sized allocation per invocation multiplies
	// across nested dictionaries. Maps grow amortizedly to the entries
	// actually decoded.
	dict := make(map[interface{}]interface{}, min(size, 16))

	for i := uint32(0); i < size && !r.IsEmpty(); i++ {
		start := r.Offset()
		var key, val interface{}
		if keyType == P18Unknown {
			if r.IsEmpty() {
				break
			}
			kt, _ := r.ReadByte()
			key = deserialize18Depth(r, kt, depth+1)
		} else {
			key = deserialize18Depth(r, keyType, depth+1)
		}
		if valueType == P18Unknown {
			if r.IsEmpty() {
				break
			}
			vt, _ := r.ReadByte()
			val = deserialize18Depth(r, vt, depth+1)
		} else {
			val = deserialize18Depth(r, valueType, depth+1)
		}
		if isHashableKey(key) {
			dict[key] = val
		}
		// Zero-width key/value types (for example BooleanTrue) consume no
		// bytes; without this break a crafted size loops without progress,
		// and nested dictionaries multiply that into quadratic work.
		if r.Offset() == start {
			break
		}
	}

	return dict
}

func deserializeHashtable18(r *BufferReader, depth int) map[interface{}]interface{} {
	size, err := r.ReadVarint32()
	if err != nil || size == 0 || size > uint32(r.Remaining()) {
		return make(map[interface{}]interface{})
	}

	// Cap the hint for the same reason as deserializeDictEntries18:
	// declared size can be padding-driven, and nested hashtables would
	// multiply hint-sized allocations per outer entry.
	dict := make(map[interface{}]interface{}, min(size, 16))

	for i := uint32(0); i < size && !r.IsEmpty(); i++ {
		if r.IsEmpty() {
			break
		}
		kt, _ := r.ReadByte()
		key := deserialize18Depth(r, kt, depth+1)
		if r.IsEmpty() {
			break
		}
		vt, _ := r.ReadByte()
		val := deserialize18Depth(r, vt, depth+1)
		if isHashableKey(key) {
			dict[key] = val
		}
	}

	return dict
}

func deserializeObjectArray18(r *BufferReader, depth int) []interface{} {
	size, err := r.ReadVarint32()
	if err != nil || size > uint32(r.Remaining()) {
		return nil
	}

	// Grow amortizedly: a hint-sized slice per nesting level would
	// multiply declared-size allocations down the descent path before
	// the corresponding input is consumed.
	arr := make([]interface{}, 0, min(size, 16))
	for i := uint32(0); i < size && !r.IsEmpty(); i++ {
		elemType, _ := r.ReadByte()
		arr = append(arr, deserialize18Depth(r, elemType, depth+1))
	}
	return arr
}

func deserializeByteArray18(r *BufferReader) []byte {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining()) {
		return nil
	}
	b, err := r.ReadBytes(int(arrLen))
	if err != nil {
		return nil
	}
	return b
}

func deserializeShortArray18(r *BufferReader) []int16 {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining())/2 {
		return nil
	}
	arr := make([]int16, arrLen)
	for i := uint32(0); i < arrLen; i++ {
		val, err := r.ReadInt16LE()
		if err != nil {
			break
		}
		arr[i] = val
	}
	return arr
}

func deserializeFloatArray18(r *BufferReader) []float32 {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining())/4 {
		return nil
	}
	arr := make([]float32, arrLen)
	for i := uint32(0); i < arrLen; i++ {
		val, err := r.ReadFloat32LE()
		if err != nil {
			break
		}
		arr[i] = val
	}
	return arr
}

func deserializeDoubleArray18(r *BufferReader) []float64 {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining())/8 {
		return nil
	}
	arr := make([]float64, arrLen)
	for i := uint32(0); i < arrLen; i++ {
		val, err := r.ReadFloat64LE()
		if err != nil {
			break
		}
		arr[i] = val
	}
	return arr
}

func deserializeStringArray18(r *BufferReader) []string {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining()) {
		return nil
	}
	arr := make([]string, arrLen)
	for i := uint32(0); i < arrLen && !r.IsEmpty(); i++ {
		arr[i] = readString18(r)
	}
	return arr
}

func deserializeCompressedIntArray18(r *BufferReader) []int32 {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining()) {
		return nil
	}
	arr := make([]int32, arrLen)
	for i := uint32(0); i < arrLen && !r.IsEmpty(); i++ {
		raw, err := r.ReadVarint32()
		if err != nil {
			break
		}
		arr[i] = DecodeZigZag32(raw)
	}
	return arr
}

func deserializeCompressedLongArray18(r *BufferReader) []int64 {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining()) {
		return nil
	}
	arr := make([]int64, arrLen)
	for i := uint32(0); i < arrLen && !r.IsEmpty(); i++ {
		raw, err := r.ReadVarint64()
		if err != nil {
			break
		}
		arr[i] = DecodeZigZag64(raw)
	}
	return arr
}

func deserializeBooleanArray18(r *BufferReader) []bool {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining())*8 {
		return nil
	}
	arr := make([]bool, arrLen)
	fullBytes := arrLen / 8
	idx := uint32(0)
	for i := uint32(0); i < fullBytes; i++ {
		b, _ := r.ReadByte()
		for bit := 0; bit < 8 && idx < arrLen; bit++ {
			arr[idx] = b&(1<<bit) != 0
			idx++
		}
	}
	for idx < arrLen {
		b, _ := r.ReadByte()
		bit := uint32(0)
		for idx < arrLen && bit < 8 {
			arr[idx] = b&(1<<bit) != 0
			idx++
			bit++
		}
	}
	return arr
}

func deserializeCustomType18(r *BufferReader, slimCode byte) interface{} {
	var typeCode byte
	if slimCode == 0 {
		typeCode, _ = r.ReadByte()
	} else {
		typeCode = slimCode - P18CustomTypeSlim
	}
	length, err := r.ReadVarint32()
	if err != nil || length > uint32(r.Remaining()) {
		_ = r.Skip(r.Remaining())
		return nil
	}
	data, _ := r.ReadBytes(int(length))
	return map[string]interface{}{
		"customTypeCode": typeCode,
		"data":           data,
	}
}

func deserializeCustomTypeArray18(r *BufferReader) []interface{} {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining()) {
		return nil
	}
	typeCode, _ := r.ReadByte()
	arr := make([]interface{}, arrLen)
	for i := uint32(0); i < arrLen && !r.IsEmpty(); i++ {
		length, err := r.ReadVarint32()
		if err != nil || length > uint32(r.Remaining()) {
			_ = r.Skip(r.Remaining())
			break
		}
		data, _ := r.ReadBytes(int(length))
		arr[i] = map[string]interface{}{
			"customTypeCode": typeCode,
			"data":           data,
		}
	}
	return arr
}

func deserializeDictionaryArray18(r *BufferReader, depth int) []map[interface{}]interface{} {
	if r.Remaining() < 2 {
		return nil
	}
	keyType, _ := r.ReadByte()
	valueType, _ := r.ReadByte()
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining()) {
		return nil
	}
	arr := make([]map[interface{}]interface{}, 0, min(arrLen, 16))
	for i := uint32(0); i < arrLen && !r.IsEmpty(); i++ {
		arr = append(arr, deserializeDictEntries18(r, keyType, valueType, depth+1))
	}
	return arr
}

func deserializeHashtableArray18(r *BufferReader, depth int) []map[interface{}]interface{} {
	arrLen, err := r.ReadVarint32()
	if err != nil || arrLen > uint32(r.Remaining()) {
		return nil
	}
	arr := make([]map[interface{}]interface{}, 0, min(arrLen, 16))
	for i := uint32(0); i < arrLen && !r.IsEmpty(); i++ {
		arr = append(arr, deserializeHashtable18(r, depth+1))
	}
	return arr
}
