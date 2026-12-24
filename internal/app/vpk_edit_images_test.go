package app

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func selectEditFixture(t *testing.T, im *editImages, name string, data []byte) VPKEditImage {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := im.selectLocal(file)
	if err != nil || info.ID == "" || info.Name != name || info.Preview == "" {
		t.Fatalf("selection %q: id=%q name=%q error=%v", name, info.ID, info.Name, err)
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("local source modified: %v", err)
	}
	// A preview and a later save must use one snapshot.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	return info
}

// Insert legal JPEG COM segments to reach an exact size independent of resolution.
func editJPEGSize(t *testing.T, size int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 27, 8)), nil); err != nil {
		t.Fatal(err)
	}
	out := make([]byte, size)
	copy(out, buf.Bytes()[:2])
	pos := 2
	for remain := size - buf.Len(); remain > 0; {
		n := min(64000, remain)
		if n < 4 {
			t.Fatal("invalid comment length")
		}
		out[pos], out[pos+1] = 0xff, 0xfe
		binary.BigEndian.PutUint16(out[pos+2:], uint16(n-2))
		pos += n
		remain -= n
	}
	copy(out[pos:], buf.Bytes()[2:])
	return out
}

func TestEditImageByteBoundary(t *testing.T) {
	im := newEditImages(t.Context())
	defer im.close()
	for _, size := range []int{editImageLimit - 1, editImageLimit, editImageLimit + 1} {
		src := editJPEGSize(t, size)
		info := selectEditFixture(t, im, "source.jpeg", src)
		ext, data, err := im.output(info.ID)
		if err != nil || ext != ".jpg" || len(data) > editImageLimit || (size <= editImageLimit) != bytes.Equal(data, src) {
			t.Fatalf("%d bytes: %s output size=%d error=%v", size, ext, len(data), err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != 27 || cfg.Height != 8 {
			t.Fatalf("resolution changed at %d: %+v, %v", size, cfg, err)
		}
	}
	large := coverIOPNG(t, 4096, 256)
	info := selectEditFixture(t, im, "large.png", large)
	if ext, data, err := im.output(info.ID); err != nil || ext != ".png" || !bytes.Equal(data, large) {
		t.Fatalf("small high-resolution file was recompressed: %s, %v", ext, err)
	}
	if _, _, err := im.output("large.png"); err == nil || im.dir != "" {
		t.Fatal("local path accepted or local image written to disk")
	}
}

func TestEditImageTransparencyAndDownsampling(t *testing.T) {
	im := newEditImages(t.Context())
	defer im.close()
	src := image.NewNRGBA(image.Rect(0, 0, 1100, 550))
	rng := rand.NewChaCha8([32]byte{44})
	_, _ = rng.Read(src.Pix)
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil || buf.Len() <= editImageLimit {
		t.Fatalf("bad fixture, %v", err)
	}
	info := selectEditFixture(t, im, "transparent.png", buf.Bytes())
	ext, data, err := im.output(info.ID)
	if err != nil || ext != ".png" || len(data) > editImageLimit {
		t.Fatalf("ext=%s size=%d error=%v", ext, len(data), err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w >= 1100 || h >= 550 || w < 2*h-1 || w > 2*h+1 {
		t.Fatalf("unexpected size %dx%d", w, h)
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a == 0xffff {
		t.Fatal("transparent image was flattened")
	}
}

func editGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{color.Transparent, color.RGBA{R: 255, A: 255}}
	first := image.NewPaletted(image.Rect(4, 2, 7, 6), palette)
	first.SetColorIndex(5, 4, 1)
	second := image.NewPaletted(image.Rect(0, 0, 9, 7), palette)
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{first, second},
		Config: image.Config{ColorModel: palette, Width: 9, Height: 7}, Delay: []int{3, 7}, LoopCount: 4})
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEditImageGIFOriginalAndStaticCanvas(t *testing.T) {
	im := newEditImages(t.Context())
	defer im.close()
	small := editGIF(t)
	info := selectEditFixture(t, im, "animation.gif", small)
	ext, data, err := im.output(info.ID)
	if err != nil || ext != ".gif" || !bytes.Equal(data, small) || info.StaticGIF ||
		info.Preview != "data:image/gif;base64,"+base64.StdEncoding.EncodeToString(small) {
		t.Fatalf("small animation not preserved: ext=%q, %v", ext, err)
	}
	got, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil || len(got.Image) != 2 || !slices.Equal(got.Delay, []int{3, 7}) || got.LoopCount != 4 {
		t.Fatalf("frames, delay or loops changed, %v", err)
	}
	// Add a valid GIF comment before the trailer.
	large := append(bytes.Clone(small[:len(small)-1]), 0x21, 0xfe)
	large = append(large, bytes.Repeat(append([]byte{255}, bytes.Repeat([]byte("x"), 255)...), 4096)...)
	large = append(large, 0, 0x3b)
	info = selectEditFixture(t, im, "large.gif", large)
	ext, data, err = im.output(info.ID)
	if err != nil || ext != ".png" || len(data) > editImageLimit || !info.StaticGIF ||
		!strings.HasPrefix(info.Preview, "data:image/png;base64,") {
		t.Fatalf("large animation not rendered as a still: %s, %v", ext, err)
	}
	frame, err := png.Decode(bytes.NewReader(data))
	if err != nil || frame.Bounds() != image.Rect(0, 0, 9, 7) {
		t.Fatalf("lost logical canvas: %v", err)
	}
	if _, _, _, a := frame.At(0, 0).RGBA(); a != 0 {
		t.Fatal("transparent border lost")
	}
	if r, _, _, a := frame.At(5, 4).RGBA(); r != 0xffff || a != 0xffff {
		t.Fatal("first frame lost its offset")
	}
}

func TestEditImageRejectsDamagedOrExcessiveSource(t *testing.T) {
	im := newEditImages(t.Context())
	defer im.close()
	good := editGIF(t)
	selected := selectEditFixture(t, im, "good.gif", good)
	path := filepath.Join(t.TempDir(), "bad.gif")
	for _, tc := range []struct {
		data []byte
		err  error
	}{
		{good[:len(good)-1], errCoverInvalid},
		{coverIOPNG(t, coverMaxEdge+1, 1), errCoverDimensions},
		{[]byte("<html>"), errCoverInvalid},
	} {
		if err := os.WriteFile(path, tc.data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := im.selectLocal(path); !errors.Is(err, tc.err) {
			t.Fatalf("got %v, want %v", err, tc.err)
		}
	}
	if _, data, err := im.output(selected.ID); err != nil || !bytes.Equal(data, good) {
		t.Fatalf("a failed selection discarded the previous selection: %v", err)
	}
}
