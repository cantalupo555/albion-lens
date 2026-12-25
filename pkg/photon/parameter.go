package photon

// Parameter is a lazily-decoded Protocol18 parameter.
type Parameter struct {
	// ID is the parameter key byte.
	ID byte
	// Kind is the Protocol18 type code of the value (see the P18* constants).
	Kind byte
	// Blob holds the exact wire bytes for Kind, starting after the type byte.
	Blob []byte
}

// Parameters is a parameter table. The parser scans into a per-call pooled
// buffer, and each Blob aliases the packet payload; the table and its Blobs
// are valid only during the handler call. Duplicate IDs are preserved in wire
// order. A nil *Parameters must not be supplied as a Params: the parser never
// passes one, and the value-receiver methods cannot defend against it.
type Parameters []Parameter

// Params is the handler-facing parameter view. A parser-supplied Params is
// valid only during the handler call; handlers must not retain it, and the
// same applies to any concrete *Parameters view behind it.
//
// Implementations differ in ways callers must not assume away: Parameters.Len
// counts duplicate IDs and its Keys are in table order (IDs may repeat),
// while MapParams.Len counts unique keys and its Keys order is unspecified.
// GetAny returns (value, true) for a present key — including a present null,
// whose value is nil — and (nil, false) for a missing key. Parameters decodes
// on demand and returns a fresh value; MapParams returns the stored value
// as-is.
type Params interface {
	Len() int
	Keys() []byte
	GetAny(key byte) (any, bool)
	// Range calls fn once per entry in iteration order, decoding each
	// Parameters entry exactly once. Duplicate IDs are yielded per
	// occurrence; MapParams yields each unique key once.
	Range(fn func(id byte, value any))
	// RangeWhere is Range limited to the entries whose ID want accepts.
	// want runs once per entry, before decoding, and a rejected entry is
	// never decoded.
	RangeWhere(want func(id byte) bool, fn func(id byte, value any))
}

// MapParams is a map-backed Params implementation for tests and callers that
// already have decoded values.
type MapParams map[byte]interface{}

// Value decodes the parameter value with the existing Protocol18 decoder.
func (p Parameter) Value() any {
	return deserialize18(NewBufferReader(p.Blob), p.Kind)
}

// Len returns the number of table entries, including duplicate IDs.
func (p Parameters) Len() int {
	return len(p)
}

// Keys returns a newly allocated slice of parameter IDs in table order; IDs
// may repeat.
func (p Parameters) Keys() []byte {
	keys := make([]byte, len(p))
	for i := range p {
		keys[i] = p[i].ID
	}
	return keys
}

// GetAny returns the last parameter with the given ID, decoding it on demand.
// The last-match rule preserves the old map decoder's overwrite semantics.
func (p Parameters) GetAny(key byte) (any, bool) {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i].ID == key {
			return p[i].Value(), true
		}
	}
	return nil, false
}

// Range calls fn once per entry in table order, decoding each entry
// exactly once. Duplicate IDs are yielded per occurrence.
func (p Parameters) Range(fn func(id byte, value any)) {
	for i := range p {
		fn(p[i].ID, p[i].Value())
	}
}

// RangeWhere calls fn in table order for each entry whose ID want accepts,
// decoding only those entries, exactly once each.
func (p Parameters) RangeWhere(want func(id byte) bool, fn func(id byte, value any)) {
	for i := range p {
		if want(p[i].ID) {
			fn(p[i].ID, p[i].Value())
		}
	}
}

// Len returns the number of unique keys.
func (m MapParams) Len() int {
	return len(m)
}

// Keys returns a newly allocated slice of map keys in unspecified order.
func (m MapParams) Keys() []byte {
	keys := make([]byte, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	return keys
}

// GetAny returns the value for key.
func (m MapParams) GetAny(key byte) (any, bool) {
	value, ok := m[key]
	return value, ok
}

// Range calls fn once per unique key in unspecified order.
func (m MapParams) Range(fn func(id byte, value any)) {
	for id, value := range m {
		fn(id, value)
	}
}

// RangeWhere calls fn in unspecified order for each key want accepts.
func (m MapParams) RangeWhere(want func(id byte) bool, fn func(id byte, value any)) {
	for id, value := range m {
		if want(id) {
			fn(id, value)
		}
	}
}
