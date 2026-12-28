package gamedata

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// The game is made with Unity, which keeps all pictures in two files: one that
// describes them and one with their pixels. They are two folders above the data.
const (
	assetsFile = "resources.assets"
	pixelsFile = "resources.assets.resS"
)

// Only this layout is read. After an update that changes it there are no pictures.
const (
	assetsVersion = 22
	maxAssetIndex = 256 << 20 // it has 35 MB
	maxAsset      = 16 << 20  // the description of a sheet has less than 1 MB
	maxSheetSide  = 16384
	maxPicture    = 512

	classMaterial = 21
	classTexture  = 28
	classScript   = 114
	formatRGBA    = 4
)

var (
	errAssets = errors.New("the layout of the game's pictures is not known")
	// ErrNoPicture means that the game has no picture with this name.
	ErrNoPicture = errors.New("no picture")
)

// Pictures reads the pictures of items from the installed game. The zero value is
// ready, and safe for concurrent use.
type Pictures struct {
	mu      sync.Mutex
	folder  string
	files   [3]fileStamp
	sprites map[string]sprite
	names   map[string]string // of the pictures, for the items that tell it
	err     error
}

// sprite is where a picture is in the pixels: a part of a sheet with many.
type sprite struct {
	sheet               int64 // position of the first byte
	side                image.Point
	x, y, width, height int
}

// PNG returns the picture of an item, without the frame of its tier. Folder is the
// one with the game's data, as LoadInstalled returns it.
func (p *Pictures) PNG(folder, name string) ([]byte, error) {
	name, _, _ = strings.Cut(name, "@") // the enchantments share one picture
	found, err := p.find(folder, name)
	if err != nil {
		return nil, err
	}
	picture, err := found.read(filepath.Join(folder, "..", "..", pixelsFile))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// find reads the description again only when the game was updated.
func (p *Pictures) find(folder, name string) (sprite, error) {
	var files [3]fileStamp
	for i, file := range []string{filepath.Join("..", "..", assetsFile), filepath.Join("..", "..", pixelsFile), itemsFile} {
		info, err := os.Stat(filepath.Join(folder, file))
		if file == itemsFile && err != nil {
			continue // it only tells more names
		}
		if err != nil {
			return sprite{}, err
		}
		files[i] = fileStamp{Size: info.Size(), Modified: info.ModTime()}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.folder != folder || !slices.EqualFunc(p.files[:], files[:], fileStamp.equal) {
		p.sprites, p.err = readSprites(filepath.Join(folder, "..", "..", assetsFile))
		p.names = readPictureNames(folder)
		p.folder, p.files = folder, files
	}
	if p.err != nil {
		return sprite{}, p.err
	}
	for _, name := range []string{p.names[name], name, tierPrefix.ReplaceAllString(name, "")} {
		if found, ok := p.sprites[name]; ok {
			return found, nil
		}
	}
	return sprite{}, ErrNoPicture
}

// tierPrefix is what the name of an item has more than its picture, when all tiers
// share one: T4_TRASH is shown as TRASH.
var tierPrefix = regexp.MustCompile(`^T[0-9]_`)

// readPictureNames returns the name of the picture of each item that has another
// one. Without the file, the names of the items are used.
func readPictureNames(folder string) map[string]string {
	names := make(map[string]string)
	_ = parseFile(folder, itemsFile, func(decoder *xml.Decoder) error {
		return eachElement(decoder, func(depth int, element xml.StartElement) {
			if picture := attribute(element, "uisprite"); depth == 2 && picture != "" {
				names[attribute(element, "uniquename")] = picture
			}
		})
	})
	return names
}

// read cuts the picture out of its sheet, and centers it in a square.
func (s sprite) read(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	side := max(s.width, s.height)
	picture := image.NewNRGBA(image.Rect(0, 0, side, side))
	left, top := (side-s.width)/2, (side-s.height)/2
	for row := range s.height {
		line := s.side.Y - 1 - s.y - row // the sheet is stored from the bottom up
		start := picture.PixOffset(left, top+row)
		position := s.sheet + int64(line*s.side.X+s.x)*4
		if _, err := file.ReadAt(picture.Pix[start:start+s.width*4], position); err != nil {
			return nil, fmt.Errorf("%s: %w", pixelsFile, err)
		}
	}
	return picture, nil
}

// asset is where the description of one object is.
type asset struct {
	start int64
	size  uint32
	class int32
}

// readSprites returns every picture by its name.
func readSprites(path string) (map[string]sprite, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scripts, others, err := readAssetIndex(file)
	if err != nil {
		return nil, err
	}
	sprites := make(map[string]sprite)
	for _, script := range scripts {
		readSheet(file, script, others, sprites)
	}
	if len(sprites) == 0 {
		return nil, errAssets
	}
	return sprites, nil
}

// readAssetIndex returns the scripts, one of which describes each sheet, and the
// materials and textures by their number.
func readAssetIndex(file io.ReaderAt) (scripts []asset, others map[int64]asset, err error) {
	header := make([]byte, 48)
	if _, err := file.ReadAt(header, 0); err != nil {
		return nil, nil, err
	}
	size, data := binary.BigEndian.Uint32(header[20:]), int64(binary.BigEndian.Uint64(header[32:]))
	if binary.BigEndian.Uint32(header[8:]) != assetsVersion || header[16] != 0 || size > maxAssetIndex {
		return nil, nil, errAssets
	}
	// Reading only what exists keeps a wrong size from asking for much memory.
	index, err := io.ReadAll(io.NewSectionReader(file, 0, int64(len(header))+int64(size)))
	if err != nil {
		return nil, nil, err
	}
	in := &assetReader{data: index, at: len(header)}
	in.skip(bytes.IndexByte(index[in.at:], 0) + 1 + 4) // version of Unity, system
	if in.byte() != 0 {
		return nil, nil, errAssets
	}
	var classes []int32
	for range in.count(4 + 1 + 2 + 16) {
		class := in.int32()
		in.skip(1 + 2 + 16)
		if class == classScript {
			in.skip(16)
		}
		classes = append(classes, class)
	}
	others = make(map[int64]asset)
	for range in.count(8 + 8 + 4 + 4) {
		in.align()
		number := in.int64()
		object := asset{start: data + in.int64(), size: uint32(in.int32())}
		kind := in.int32()
		if in.failed || kind < 0 || int(kind) >= len(classes) {
			return nil, nil, errAssets
		}
		switch object.class = classes[kind]; object.class {
		case classScript:
			scripts = append(scripts, object)
		case classMaterial, classTexture:
			others[number] = object
		}
	}
	if in.failed {
		return nil, nil, errAssets
	}
	return scripts, others, nil
}

// readSheet adds the pictures of a sheet to sprites. Most scripts are something
// else, which it leaves out, as it does a sheet with pixels it cannot read.
func readSheet(file io.ReaderAt, script asset, others map[int64]asset, sprites map[string]sprite) {
	const headSize = 56
	head := make([]byte, headSize)
	if script.size < headSize {
		return
	}
	if _, err := file.ReadAt(head, script.start); err != nil {
		return
	}
	in := &assetReader{data: head}
	in.skip(12 + 4 + 12) // object, enabled, script
	name, width, height, inFile, material := in.int32(), in.int32(), in.int32(), in.int32(), in.int64()
	if name != 0 || inFile != 0 || width <= 0 || width > maxSheetSide || height <= 0 || height > maxSheetSide {
		return
	}
	pixels, ok := sheetPixels(file, others, material, width, height)
	if !ok {
		return
	}
	in = &assetReader{data: script.read(file), at: headSize - 4}
	found := make(map[string]sprite)
	for range in.count(4 + 18*4) {
		name := in.string()
		x, y, w, h := in.int32(), in.int32(), in.int32(), in.int32()
		in.skip(14 * 4) // borders and margins
		if in.failed {
			return
		}
		if name != "" && x >= 0 && y >= 0 && w > 0 && h > 0 && w <= maxPicture && h <= maxPicture && x <= width-w && y <= height-h {
			found[name] = sprite{
				sheet: pixels, side: image.Pt(int(width), int(height)),
				x: int(x), y: int(y), width: int(w), height: int(h),
			}
		}
	}
	for name, picture := range found {
		if _, taken := sprites[name]; !taken {
			sprites[name] = picture
		}
	}
}

// sheetPixels returns where the pixels of a material's texture start. It reports
// false when they are not plain colors of the given size.
func sheetPixels(file io.ReaderAt, others map[int64]asset, material int64, width, height int32) (int64, bool) {
	if others[material].class != classMaterial {
		return 0, false
	}
	data := others[material].read(file)
	key := []byte("\x08\x00\x00\x00_MainTex")
	at := bytes.Index(data, key)
	if at < 0 {
		return 0, false
	}
	in := &assetReader{data: data, at: at + len(key)}
	inFile, number := in.int32(), in.int64()
	if in.failed || inFile != 0 || others[number].class != classTexture {
		return 0, false
	}
	data = others[number].read(file)
	in = &assetReader{data: data}
	_ = in.string()
	in.skip(4)
	w, h := in.int32(), in.int32()
	in.skip(4 + 4)
	format := in.int32()
	path := binary.LittleEndian.AppendUint32(nil, uint32(len(pixelsFile)))
	end := bytes.LastIndex(data, append(path, pixelsFile...))
	if in.failed || w != width || h != height || format != formatRGBA || end < in.at+12 {
		return 0, false
	}
	in.at = end - 12
	start, size := in.int64(), in.int32()
	return start, start >= 0 && int64(size) >= int64(w)*int64(h)*4
}

func (a asset) read(file io.ReaderAt) []byte {
	if a.size > maxAsset {
		return nil
	}
	data := make([]byte, a.size)
	if _, err := file.ReadAt(data, a.start); err != nil {
		return nil
	}
	return data
}

// assetReader reads values one after the other. When the data ends too early it
// sets failed, and returns zeros from then on.
type assetReader struct {
	data   []byte
	at     int
	failed bool
}

func (r *assetReader) next(size int) []byte {
	if r.failed || size < 0 || size > len(r.data)-r.at {
		r.failed = true
		return make([]byte, 8)
	}
	r.at += size
	return r.data[r.at-size : r.at]
}

func (r *assetReader) skip(size int) { r.next(size) }
func (r *assetReader) byte() byte    { return r.next(1)[0] }
func (r *assetReader) int32() int32  { return int32(binary.LittleEndian.Uint32(r.next(4))) }
func (r *assetReader) int64() int64  { return int64(binary.LittleEndian.Uint64(r.next(8))) }
func (r *assetReader) align()        { r.skip(-r.at & 3) }

// count is the length of a list. A list that does not fit, when every entry has at
// least size bytes, is wrong: going through it could take all the memory.
func (r *assetReader) count(size int) int {
	count := int(r.int32())
	if count < 0 || count > (len(r.data)-r.at)/size {
		r.failed = true
		return 0
	}
	return count
}

func (r *assetReader) string() string {
	text := string(r.next(r.count(1)))
	r.align()
	return text
}
