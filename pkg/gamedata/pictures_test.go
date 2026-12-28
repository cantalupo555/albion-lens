package gamedata

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/gametest"
)

type places = map[string][4]int32

// pictureFolder returns the folder of the data of a game with these sheets.
func pictureFolder(t *testing.T, sheets ...gametest.Sheet) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "StreamingAssets", "GameData")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	gametest.WritePictures(t, folder, sheets...)
	return folder
}

// checkPicture expects the part of a sheet at place, centered in a square.
func checkPicture(t *testing.T, data []byte, sheet int, place [4]int32) {
	t.Helper()
	picture, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	x, y, width, height := int(place[0]), int(place[1]), int(place[2]), int(place[3])
	side := max(width, height)
	if got := picture.Bounds().Size(); got.X != side || got.Y != side {
		t.Fatalf("size %v, want %d", got, side)
	}
	left, top := (side-width)/2, (side-height)/2
	for row := range side {
		for column := range side {
			var want color.NRGBA
			if c, r := column-left, row-top; c >= 0 && c < width && r >= 0 && r < height {
				p := gametest.PixelAt(sheet, x+c, y+r)
				want = color.NRGBA{R: p[0], G: p[1], B: p[2], A: p[3]}
			}
			if got := color.NRGBAModel.Convert(picture.At(column, row)); got != want {
				t.Fatalf("pixel %d,%d = %v, want %v", column, row, got, want)
			}
		}
	}
}

func TestPictures(t *testing.T) {
	coin, bone, edge := [4]int32{1, 2, 5, 3}, [4]int32{0, 0, 2, 5}, [4]int32{4, 2, 4, 4}
	folder := pictureFolder(t,
		gametest.Sheet{Pictures: places{"COIN": coin, "BONE": bone}},
		gametest.Sheet{Pictures: places{"EDGE": edge, "COIN": {0, 0, 1, 1}}})
	var pictures Pictures
	for _, want := range []struct {
		name  string
		sheet int
		place [4]int32
	}{{"COIN", 0, coin}, {"COIN@2", 0, coin}, {"BONE", 0, bone}, {"EDGE", 1, edge}} {
		data, err := pictures.PNG(folder, want.name)
		if err != nil {
			t.Fatalf("%s: %v", want.name, err)
		}
		checkPicture(t, data, want.sheet, want.place)
	}
	if _, err := pictures.PNG(folder, "NOTHING"); !errors.Is(err, ErrNoPicture) {
		t.Errorf("got %v", err)
	}
}

func TestPicturesFollowTheGame(t *testing.T) {
	// Only what changes may tell the files apart.
	setTimes := func(folder string, assets, pixels int) {
		for file, hours := range map[string]int{assetsFile: assets, pixelsFile: pixels} {
			at := time.Date(2026, 1, 1, hours, 0, 0, 0, time.UTC)
			if err := os.Chtimes(filepath.Join(folder, "..", "..", file), at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	var pictures Pictures
	first := pictureFolder(t, gametest.Sheet{Pictures: places{"COIN": {0, 0, 2, 2}}})
	setTimes(first, 0, 0)
	if _, err := pictures.PNG(first, "COIN"); err != nil {
		t.Fatal(err)
	}
	moved := [4]int32{3, 1, 2, 2}
	gametest.WritePictures(t, first, gametest.Sheet{Pictures: places{"COIN": moved}})
	// Files that look the same are not read again: it takes long, for every icon.
	setTimes(first, 0, 0)
	same, err := pictures.PNG(first, "COIN")
	if err != nil {
		t.Fatal(err)
	}
	checkPicture(t, same, 0, [4]int32{0, 0, 2, 2})
	// An update of the game moves the pictures.
	setTimes(first, 1, 0)
	data, err := pictures.PNG(first, "COIN")
	if err != nil {
		t.Fatal(err)
	}
	checkPicture(t, data, 0, moved)
	// So does an update that changes only the pixels, by their time or size.
	for i, change := range []func(){
		func() { setTimes(first, 1, 1) },
		func() {
			pixels, err := os.OpenFile(filepath.Join(first, "..", "..", pixelsFile), os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := pixels.WriteString("more"); err != nil {
				t.Fatal(err)
			}
			if err := pixels.Close(); err != nil {
				t.Fatal(err)
			}
			setTimes(first, 1, 1)
		},
	} {
		place := [4]int32{int32(i), 3, 2, 2}
		gametest.WritePictures(t, first, gametest.Sheet{Pictures: places{"COIN": place}})
		change()
		if data, err = pictures.PNG(first, "COIN"); err != nil {
			t.Fatal(err)
		}
		checkPicture(t, data, 0, place)
	}
	// The user chose another folder, with files of the same time and size.
	gametest.WritePictures(t, first, gametest.Sheet{Pictures: places{"COIN": {0, 0, 2, 2}}})
	setTimes(first, 2, 2)
	if _, err := pictures.PNG(first, "COIN"); err != nil {
		t.Fatal(err)
	}
	place := [4]int32{5, 2, 2, 2}
	second := pictureFolder(t, gametest.Sheet{Pictures: places{"COIN": place}})
	setTimes(second, 2, 2)
	if data, err = pictures.PNG(second, "COIN"); err != nil {
		t.Fatal(err)
	}
	checkPicture(t, data, 0, place)
	if _, err := pictures.PNG(t.TempDir(), "BONE"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("without the files: %v", err)
	}
}

func TestPicturesLeaveOutWhatTheyCannotRead(t *testing.T) {
	good := gametest.Sheet{Pictures: places{"COIN": {0, 0, 2, 2}}}
	for name, bad := range map[string]gametest.Sheet{
		"compressed": {Pictures: places{"BAD": {0, 0, 2, 2}}, Format: 12},
		"cut":        {Pictures: places{"BAD": {0, 0, 2, 2}}, Cut: 4},
		"no head":    {Pictures: places{"BAD": {0, 0, 2, 2}}, Cut: 81}, // 55 bytes left of 136
		"too wide":   {Pictures: places{"BAD": {7, 0, 2, 2}}},
		"too high":   {Pictures: places{"BAD": {0, 5, 2, 2}}},
		"negative":   {Pictures: places{"BAD": {-1, 0, 2, 2}}},
		"empty":      {Pictures: places{"BAD": {0, 0, 0, 2}}},
		"huge":       {Pictures: places{"BAD": {0, 0, maxPicture + 1, 2}}, Width: maxPicture + 1},
		"huge below": {Pictures: places{"BAD": {0, 0, 2, maxPicture + 1}}, Height: maxPicture + 1},
		"negative y": {Pictures: places{"BAD": {0, -1, 2, 2}}},
		"flat":       {Pictures: places{"BAD": {0, 0, 2, 0}}},
		"short":      {Pictures: places{"BAD": {0, 0, 2, 2}}, Missing: 1},
		"overflow":   {Pictures: places{"BAD": {1<<31 - 1, 0, 2, 2}}},
		"far away":   {Pictures: places{"BAD": {0, 0, 2, 2}}, Shift: 1 << 40},
		"before":     {Pictures: places{"BAD": {0, 0, 2, 2}}, Shift: -1 << 40},
	} {
		folder := pictureFolder(t, good, bad)
		var pictures Pictures
		want := ErrNoPicture
		if name == "far away" {
			want = io.EOF // only the pixels tell
		}
		if data, err := pictures.PNG(folder, "BAD"); !errors.Is(err, want) {
			t.Errorf("%s: got %d bytes, %v", name, len(data), err)
		}
		if _, err := pictures.PNG(folder, "COIN"); err != nil {
			t.Errorf("%s: the good sheet was lost: %v", name, err)
		}
	}
}

// A sheet with a nameless picture must not give it to every item without another.
func TestPicturesWithoutAName(t *testing.T) {
	folder := pictureFolder(t, gametest.Sheet{Pictures: places{"": {0, 0, 1, 1}, "COIN": {2, 0, 1, 1}}})
	var pictures Pictures
	if _, err := pictures.PNG(folder, "NOTHING"); !errors.Is(err, ErrNoPicture) {
		t.Errorf("got %v", err)
	}
	data, err := pictures.PNG(folder, "COIN")
	if err != nil {
		t.Fatal(err)
	}
	checkPicture(t, data, 0, [4]int32{2, 0, 1, 1})
}

// The page asks for many icons at once. The race detector does the checking.
func TestPicturesAtTheSameTime(t *testing.T) {
	sheet := gametest.Sheet{Pictures: places{"COIN": {0, 0, 2, 2}}}
	folders := []string{pictureFolder(t, sheet), pictureFolder(t, sheet)}
	var pictures Pictures
	var group sync.WaitGroup
	for i := range 20 {
		group.Go(func() {
			if _, err := pictures.PNG(folders[i%2], "COIN"); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
}

func TestPicturesByTheNameTheGameUses(t *testing.T) {
	folder := pictureFolder(t, gametest.Sheet{Pictures: places{
		"TRASH": {0, 0, 1, 1}, "BARREL": {1, 0, 1, 1}, "T4_MORTAR": {2, 0, 1, 1}, "T4_OWN": {3, 0, 1, 1}, "OWN": {4, 0, 1, 1},
	}})
	gametest.Write(t, folder, map[string]string{"items": `<items>
  <item uniquename="T4_OWN" uisprite="MISSING" />
  <item uniquename="T4_MORTAR" uisprite="BARREL"><item uniquename="T4_OWN" uisprite="BARREL" /></item>
</items>`})
	var pictures Pictures
	for name, x := range map[string]int32{"T4_TRASH": 0, "T8_TRASH@1": 0, "T4_MORTAR": 1, "T4_OWN": 3, "T5_OWN": 4} {
		data, err := pictures.PNG(folder, name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		checkPicture(t, data, 0, [4]int32{x, 0, 1, 1})
	}
	// An update may change only the names.
	gametest.Write(t, folder, map[string]string{"items": `<items><item uniquename="T4_MORTAR" uisprite="TRASH" /></items>`})
	data, err := pictures.PNG(folder, "T4_MORTAR")
	if err != nil {
		t.Fatal(err)
	}
	checkPicture(t, data, 0, [4]int32{0, 0, 1, 1})
}

// A wrong length must not make the app go through a list that is not there.
func TestPicturesOfALongList(t *testing.T) {
	const length = 8 << 20
	file := make([]byte, 48, 48+20+length)
	binary.BigEndian.PutUint32(file[8:], assetsVersion)
	binary.BigEndian.PutUint32(file[20:], 20+length)
	file = append(file, "6000.3.12f1\x00\x18\x00\x00\x00\x00"...)
	file = binary.LittleEndian.AppendUint32(file, length-100)
	file = file[:cap(file)]
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _, err := readAssetIndex(bytes.NewReader(file))
	runtime.ReadMemStats(&after)
	if !errors.Is(err, errAssets) {
		t.Errorf("got %v", err)
	}
	// Reading the file itself takes a few times its size.
	if used := after.TotalAlloc - before.TotalAlloc; used > 10*length {
		t.Errorf("took %d MB for a file of %d MB", used>>20, length>>20)
	}
}

type zeros struct{}

func (zeros) ReadAt(p []byte, _ int64) (int, error) { return len(p), nil }

func TestPicturesOfAHugeAsset(t *testing.T) {
	if got := (asset{size: maxAsset}).read(zeros{}); len(got) != maxAsset {
		t.Errorf("read %d bytes of the largest", len(got))
	}
	if got := (asset{size: maxAsset + 1}).read(zeros{}); got != nil {
		t.Errorf("read %d bytes", len(got))
	}
}

func TestPicturesOfAChangedSheet(t *testing.T) {
	const (
		scriptName, scriptWidth, scriptHeight, scriptFile = 28, 32, 36, 40
		textureWidth, textureHeight                       = 20, 24
	)
	put := func(data []byte, at int, value uint32) { binary.LittleEndian.PutUint32(data[at:], value) }
	// Larger than any sheet, in both descriptions, with enough pixels.
	huge := func(inScript, inTexture int) func(script, texture []byte) {
		return func(script, texture []byte) {
			put(script, inScript, maxSheetSide+1)
			put(texture, inTexture, maxSheetSide+1)
			put(texture, bytes.Index(texture, []byte(pixelsFile))-8, 1<<31-1)
		}
	}
	for name, edit := range map[string]func(script, texture []byte){
		"named":         func(script, _ []byte) { put(script, scriptName, 4) },
		"other file":    func(script, _ []byte) { put(script, scriptFile, 1) },
		"too wide":      huge(scriptWidth, textureWidth),
		"too high":      huge(scriptHeight, textureHeight),
		"other width":   func(_, texture []byte) { put(texture, textureWidth, gametest.SheetWidth-1) },
		"other height":  func(_, texture []byte) { put(texture, textureHeight, gametest.SheetHeight-1) },
		"other pixels":  func(_, texture []byte) { texture[bytes.Index(texture, []byte(pixelsFile))] = 'R' },
		"no dimensions": func(script, _ []byte) { put(script, scriptWidth, 0) },
	} {
		place := places{"BAD": {0, 0, 2, 2}}
		folder := pictureFolder(t, gametest.Sheet{Pictures: places{"COIN": {0, 0, 2, 2}}}, gametest.Sheet{Pictures: place, Edit: edit})
		if data, err := new(Pictures).PNG(folder, "BAD"); !errors.Is(err, ErrNoPicture) {
			t.Errorf("%s: got %d bytes, %v", name, len(data), err)
		}
	}
}

// Whatever an update of the game does to the file, the app must go on.
func TestPicturesOfAnotherLayout(t *testing.T) {
	folder := pictureFolder(t, gametest.Sheet{Pictures: places{"COIN": {0, 0, 2, 2}}})
	path := filepath.Join(folder, "..", "..", assetsFile)
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	read := func(content []byte) error {
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := new(Pictures).PNG(folder, "COIN")
		return err
	}
	for at, value := range map[int]byte{11: 23, 16: 1, 20: 0xff, 64: 1} {
		changed := bytes.Clone(whole)
		changed[at] = value
		if err := read(changed); !errors.Is(err, errAssets) {
			t.Errorf("byte %d as %d: %v", at, value, err)
		}
	}
	for size := range whole {
		_ = read(whole[:size])
		changed := bytes.Clone(whole)
		changed[size] ^= 0xff
		_ = read(changed)
	}
	if err := read(whole); err != nil {
		t.Error(err)
	}
	hidden := pictureFolder(t, gametest.Sheet{Pictures: places{"COIN": {0, 0, 2, 2}}, Format: 12})
	if _, err := new(Pictures).PNG(hidden, "COIN"); !errors.Is(err, errAssets) {
		t.Errorf("without a sheet that can be read: %v", err)
	}
	// The reason stays the same when it is asked for again.
	_ = read(whole[:60])
	var pictures Pictures
	for range 2 {
		if _, err := pictures.PNG(folder, "COIN"); !errors.Is(err, errAssets) {
			t.Errorf("got %v", err)
		}
	}
	if err := os.WriteFile(path, whole, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := pictures.PNG(folder, "COIN"); err != nil {
		t.Errorf("after an update that can be read: %v", err)
	}
}
