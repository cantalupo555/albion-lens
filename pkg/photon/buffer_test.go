package photon

import (
	"testing"
)

func TestNewBufferReader(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5}
	r := NewBufferReader(data)

	if r == nil {
		t.Fatal("NewBufferReader returned nil")
	}

	if r.Remaining() != 5 {
		t.Errorf("Expected Remaining()=5, got %d", r.Remaining())
	}
}

func TestBufferReaderCanRead(t *testing.T) {
	data := []byte{1, 2, 3}
	r := NewBufferReader(data)

	if !r.CanRead(3) {
		t.Error("CanRead(3) should be true")
	}

	if r.CanRead(4) {
		t.Error("CanRead(4) should be false")
	}

	if r.IsEmpty() {
		t.Error("IsEmpty() should be false")
	}
}

func TestBufferReaderSkip(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5}
	r := NewBufferReader(data)

	err := r.Skip(2)
	if err != nil {
		t.Errorf("Skip(2) failed: %v", err)
	}

	if r.Remaining() != 3 {
		t.Errorf("Expected Remaining()=3 after Skip(2), got %d", r.Remaining())
	}

	err = r.Skip(10)
	if err != ErrBufferUnderflow {
		t.Errorf("Expected ErrBufferUnderflow, got %v", err)
	}
}

func TestBufferReaderReadByte(t *testing.T) {
	data := []byte{0xAB, 0xCD}
	r := NewBufferReader(data)

	val, err := r.ReadByte()
	if err != nil {
		t.Errorf("ReadByte failed: %v", err)
	}
	if val != 0xAB {
		t.Errorf("Expected 0xAB, got 0x%X", val)
	}

	val, err = r.ReadByte()
	if err != nil {
		t.Errorf("ReadByte failed: %v", err)
	}
	if val != 0xCD {
		t.Errorf("Expected 0xCD, got 0x%X", val)
	}

	_, err = r.ReadByte()
	if err != ErrBufferUnderflow {
		t.Errorf("Expected ErrBufferUnderflow, got %v", err)
	}
}

func TestBufferReaderReadUint32(t *testing.T) {
	// Big-endian: 0x01020304 = 16909060
	data := []byte{0x01, 0x02, 0x03, 0x04}
	r := NewBufferReader(data)

	val, err := r.ReadUint32()
	if err != nil {
		t.Errorf("ReadUint32 failed: %v", err)
	}
	if val != 16909060 {
		t.Errorf("Expected 16909060, got %d", val)
	}
}

func TestBufferReaderReadInt32(t *testing.T) {
	// Big-endian: 0xFFFFFFFF = -1 as int32
	data := []byte{0xFF, 0xFF, 0xFF, 0xFF}
	r := NewBufferReader(data)

	val, err := r.ReadInt32()
	if err != nil {
		t.Errorf("ReadInt32 failed: %v", err)
	}
	if val != -1 {
		t.Errorf("Expected -1, got %d", val)
	}
}

func TestBufferReaderReadBytes(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5}
	r := NewBufferReader(data)

	bytes, err := r.ReadBytes(3)
	if err != nil {
		t.Errorf("ReadBytes(3) failed: %v", err)
	}
	if len(bytes) != 3 || bytes[0] != 1 || bytes[1] != 2 || bytes[2] != 3 {
		t.Errorf("Expected [1,2,3], got %v", bytes)
	}

	// Verify it's a copy
	bytes[0] = 99
	if r.data[0] != 1 {
		t.Error("ReadBytes should return a copy, not a reference")
	}
}

func TestBufferReaderReadBytesNoCopy(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5}
	r := NewBufferReader(data)

	bytes, err := r.ReadBytesNoCopy(3)
	if err != nil {
		t.Errorf("ReadBytesNoCopy(3) failed: %v", err)
	}
	if len(bytes) != 3 {
		t.Errorf("Expected length 3, got %d", len(bytes))
	}
}

func TestBufferReaderRemainingBytes(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5}
	r := NewBufferReader(data)

	r.Skip(2)

	remaining := r.RemainingBytes()
	if len(remaining) != 3 {
		t.Errorf("Expected 3 remaining bytes, got %d", len(remaining))
	}
	if remaining[0] != 3 {
		t.Errorf("Expected first remaining byte to be 3, got %d", remaining[0])
	}
}

func TestBufferReaderEmptyBuffer(t *testing.T) {
	r := NewBufferReader([]byte{})

	if !r.IsEmpty() {
		t.Error("Empty buffer should return IsEmpty()=true")
	}

	_, err := r.ReadByte()
	if err != ErrBufferUnderflow {
		t.Errorf("Expected ErrBufferUnderflow for empty buffer, got %v", err)
	}
}

func TestBufferReaderOffsetAndSlice(t *testing.T) {
	data := []byte{10, 20, 30, 40}
	r := NewBufferReader(data)
	if got := r.Offset(); got != 0 {
		t.Fatalf("Offset() = %d, want 0", got)
	}
	if err := r.Skip(1); err != nil {
		t.Fatalf("Skip(1): %v", err)
	}
	start := r.Offset()
	if start != 1 {
		t.Fatalf("Offset() after Skip = %d, want 1", start)
	}
	if err := r.Skip(2); err != nil {
		t.Fatalf("Skip(2): %v", err)
	}
	got := r.Slice(start, r.Offset())
	if len(got) != 2 || got[0] != 20 || got[1] != 30 {
		t.Fatalf("Slice(1,3) = %v, want [20 30]", got)
	}
	if got := r.Slice(0, 1); len(got) != 1 || r.Offset() != 3 {
		t.Fatalf("Slice(0,1) at offset 3 = %v with Offset()=%d, want Slice not to advance", got, r.Offset())
	}
	if len(got) > 0 && &got[0] != &data[start] {
		t.Fatalf("Slice(1,3) does not alias the backing array (&got[0]=%p, want &data[%d]=%p)", &got[0], start, &data[start])
	}
	if got := r.Offset(); got != 3 {
		t.Fatalf("Offset() after Slice = %d, want 3 (Slice must not advance)", got)
	}
}

func TestBufferReaderSliceClamps(t *testing.T) {
	r := NewBufferReader([]byte{1, 2, 3})

	if got := r.Slice(-1, 2); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("Slice(-1,2) = %v, want [1 2]", got)
	}
	if got := r.Slice(0, 99); len(got) != 3 {
		t.Fatalf("Slice(0,99) = %v, want len 3", got)
	}
	if got := r.Offset(); got != 0 {
		t.Fatalf("Offset() after Slice(0,99) = %d, want 0 (Slice must not advance)", got)
	}
	if got := r.Slice(2, 1); got != nil {
		t.Fatalf("Slice(2,1) = %v, want nil", got)
	}
	if got := r.Slice(5, 5); got == nil || len(got) != 0 {
		t.Fatalf("Slice(5,5) = %v, want non-nil empty after clamping start to len", got)
	}
	if got := r.Slice(4, 4); got == nil || len(got) != 0 {
		t.Fatalf("Slice(4,4) = %v, want non-nil empty after clamping start to len", got)
	}
	if got := r.Slice(-5, -1); got == nil || len(got) != 0 {
		t.Fatalf("Slice(-5,-1) = %v, want non-nil empty after clamping both bounds to 0", got)
	}
	if got := r.Slice(0, -1); got == nil || len(got) != 0 {
		t.Fatalf("Slice(0,-1) = %v, want non-nil empty after clamping end to 0", got)
	}
	if got := r.Offset(); got != 0 {
		t.Fatalf("Offset() after Slice calls = %d, want 0", got)
	}
}
