package gametest

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// Sheet is a sheet of pictures as the game stores it. The zero values are what the
// game has, and the others make a sheet that cannot be read.
type Sheet struct {
	Pictures map[string][4]int32 // x, y, width and height from the top left
	Format   int32               // 4, which is RGBA, when zero
	Shift    int64               // moves its pixels away from where they are
	Cut      int                 // bytes left out at the end of the description
	Missing  int32               // bytes that its pixels say to be short of
	// Edit changes the description of the sheet and of its texture.
	Edit   func(script, texture []byte)
	Width  int // SheetWidth when zero
	Height int // SheetHeight when zero
}

// SheetWidth and SheetHeight are the usual size of a sheet.
const (
	SheetWidth  = 8
	SheetHeight = 6
)

// PixelAt is the color of a sheet at a point from its top left.
func PixelAt(sheet, x, y int) [4]byte { return [4]byte{byte(sheet + 1), byte(x), byte(y), 200} }

// WritePictures puts the game's pictures where they belong for the data in folder,
// which must be two folders below them.
func WritePictures(t testing.TB, folder string, sheets ...Sheet) {
	t.Helper()
	const pixelsFile = "resources.assets.resS"
	var pixels []byte
	type object struct {
		number int64
		kind   int32
		data   []byte
	}
	objects := []object{{1, 0, []byte("something else")}, {2, 3, make([]byte, 80)}}
	for i, sheet := range sheets {
		width, height := cmp.Or(sheet.Width, SheetWidth), cmp.Or(sheet.Height, SheetHeight)
		script, material, texture := int64(i*3+10), int64(i*3+11), int64(i*3+12)
		var body unityFile
		body.add(int32(0), int64(1), int32(1), int32(1), int64(2202), int32(0))
		body.add(int32(width), int32(height), int32(0), material, int32(len(sheet.Pictures)))
		for name, place := range sheet.Pictures {
			body.text(name)
			body.add(place, [14]int32{})
		}
		if sheet.Cut < 0 || sheet.Cut > body.Len() {
			t.Fatalf("cannot cut %d of %d bytes", sheet.Cut, body.Len())
		}
		description := body.Bytes()[:body.Len()-sheet.Cut]
		objects = append(objects, object{script, 3, description})

		body = unityFile{}
		body.text("ItemAtlas")
		body.add(int32(7))
		body.text("_MainTex")
		body.add(int32(0), texture, [4]float32{1, 1})
		objects = append(objects, object{material, 1, body.Bytes()})

		body = unityFile{}
		body.text("ItemAtlas")
		body.add(int32(0), int32(width), int32(height), int32(width*height*4), int32(0), cmp.Or(sheet.Format, 4), [10]int32{})
		body.add(int64(len(pixels))+sheet.Shift, int32(width*height*4)-sheet.Missing)
		body.text(pixelsFile)
		objects = append(objects, object{texture, 2, body.Bytes()})
		if sheet.Edit != nil {
			sheet.Edit(description, body.Bytes())
		}

		for y := height - 1; y >= 0; y-- { // from the bottom up
			for x := range width {
				color := PixelAt(i, x, y)
				pixels = append(pixels, color[:]...)
			}
		}
	}

	var index, data unityFile
	index.Write(make([]byte, 48)) // so that the alignment is the one of the file
	index.WriteString("6000.3.12f1\x00")
	index.add(int32(24), false, int32(4))
	for _, class := range []int32{1, 21, 28, 114} {
		index.add(class, false, int16(-1), [16]byte{})
		if class == 114 {
			index.add([16]byte{})
		}
	}
	index.add(int32(len(objects)))
	for _, object := range objects {
		index.align()
		index.add(object.number, int64(data.Len()), int32(len(object.data)), object.kind)
		data.Write(object.data)
		data.align()
	}
	file := index.Bytes()
	binary.BigEndian.PutUint32(file[8:], 22)
	binary.BigEndian.PutUint32(file[20:], uint32(len(file)-48))
	binary.BigEndian.PutUint64(file[24:], uint64(len(file)+data.Len()))
	binary.BigEndian.PutUint64(file[32:], uint64(len(file)))
	above := filepath.Join(folder, "..", "..")
	for name, content := range map[string][]byte{"resources.assets": append(file, data.Bytes()...), pixelsFile: pixels} {
		if err := os.WriteFile(filepath.Join(above, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type unityFile struct{ bytes.Buffer }

func (f *unityFile) add(values ...any) {
	for _, value := range values {
		if err := binary.Write(f, binary.LittleEndian, value); err != nil {
			panic(err) // a type without a fixed size
		}
	}
}

func (f *unityFile) align() { f.Write(make([]byte, -f.Len()&3)) }

func (f *unityFile) text(text string) {
	f.add(int32(len(text)))
	f.WriteString(text)
	f.align()
}
