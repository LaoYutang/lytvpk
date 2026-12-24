package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const editImageLimit = 1 << 20

type VPKEditImage struct {
	ID        string `json:"id"`
	Preview   string `json:"preview"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Name      string `json:"name"`
	StaticGIF bool   `json:"staticGIF"`
}

// Only these opaque IDs cross the bridge. Original Workshop files live in a
// private session directory. A local selection is a snapshot held in memory.
type editOriginal struct {
	info VPKEditImage
	hash [sha256.Size]byte
	path string
	data []byte
	ext  string
}

type editImages struct {
	ctx       context.Context
	mu        sync.Mutex
	dir       string
	local     *editOriginal
	content   map[[sha256.Size]byte]*editOriginal
	sources   map[string]*editImageSource
	active    map[string]*editImageSource
	slots     chan struct{}
	query     *editWorkshopQuery
	currentID string
}

func newEditImages(ctx context.Context) *editImages {
	return &editImages{
		ctx: ctx, slots: make(chan struct{}, 3),
		content: make(map[[sha256.Size]byte]*editOriginal),
		sources: make(map[string]*editImageSource),
	}
}

// The owner cancels the session and waits for all bridge calls before cleanup.
func (im *editImages) close() {
	if im.dir != "" {
		if err := os.RemoveAll(im.dir); err != nil {
			log.Printf("清理 MOD 编辑临时图片失败：%v", err)
		}
	}
}

func (a *App) chooseEditImage(im *editImages) (VPKEditImage, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "选择 MOD 缩略图",
		Filters: []runtime.FileFilter{{DisplayName: "图片（JPG、JPEG、PNG、GIF）", Pattern: "*.jpg;*.jpeg;*.png;*.gif"}},
	})
	if err != nil || path == "" {
		return VPKEditImage{}, err
	}
	return im.selectLocal(path)
}

func (im *editImages) selectLocal(path string) (VPKEditImage, error) {
	original, err := readEditOriginal(im.ctx, path, true)
	if err != nil {
		return VPKEditImage{}, err
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	if err := im.ctx.Err(); err != nil {
		return VPKEditImage{}, err
	}
	im.local = original
	return original.info, nil
}

func readEditBytes(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, errCoverInvalid
	}
	if info.Size() > coverMaxBytes {
		return nil, errCoverTooLarge
	}
	file, err := openCoverFile(path)
	if err != nil {
		return nil, errors.New("无法打开图片，请检查文件权限")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Size() != info.Size() {
		return nil, errCoverInvalid
	}
	data := make([]byte, opened.Size())
	if _, err := io.ReadFull(file, data); err != nil {
		return nil, errCoverInvalid
	}
	if after, err := file.Stat(); err != nil || opened.Size() != after.Size() || !opened.ModTime().Equal(after.ModTime()) {
		return nil, errors.New("读取期间图片已改变，请重新选择")
	}
	return data, nil
}

// Validate the exact bytes being selected. The limits and GIF checks match
// the downloader's readCover, including all frames, before exposing a preview.
func decodeEditImage(data []byte) (image.Image, string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "gif" && format != "jpeg" && format != "png") {
		return nil, "", errCoverInvalid
	}
	if min(cfg.Width, cfg.Height) <= 0 || max(cfg.Width, cfg.Height) > coverMaxEdge || cfg.Width*cfg.Height > coverMaxPixels {
		return nil, "", errCoverDimensions
	}
	if format == "gif" {
		frame, err := decodeCoverGIF(data)
		if err != nil {
			return nil, "", err
		}
		// The first frame can occupy only part of the logical screen.
		canvas := image.NewNRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Src)
		return canvas, format, nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", errCoverInvalid
	}
	return src, format, nil
}

func readEditOriginal(ctx context.Context, path string, local bool) (*editOriginal, error) {
	select {
	case coverDecoders <- struct{}{}:
		defer func() { <-coverDecoders }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := readEditBytes(path)
	if err != nil {
		return nil, err
	}
	src, format, err := decodeEditImage(data)
	if err != nil {
		return nil, err
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	info := VPKEditImage{ID: rand.Text(), Width: w, Height: h, StaticGIF: format == "gif" && len(data) > editImageLimit}
	original := &editOriginal{hash: sha256.Sum256(data), ext: "." + format}
	if format == "jpeg" {
		original.ext = ".jpg"
	}
	if local {
		original.data = data
		info.Name = filepath.Base(path)
	} else {
		original.path = path
	}
	// A still is only for display. Saving always starts with the original.
	if len(data) > editImageLimit {
		var preview bytes.Buffer
		if err := png.Encode(&preview, coverStill(src, image.Config{Width: w, Height: h})); err != nil {
			return nil, err
		}
		format, data = "png", preview.Bytes()
	}
	info.Preview = "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(data)
	original.info = info
	return original, ctx.Err()
}

func (im *editImages) output(id string) (string, []byte, error) {
	im.mu.Lock()
	// Completed files survive ID changes for reuse, but a stale selection
	// from another gallery cannot be committed to the current draft.
	var original *editOriginal
	if im.local != nil && im.local.info.ID == id {
		original = im.local
	} else {
		for _, item := range im.active {
			if item.original != nil && item.original.info.ID == id {
				original = item.original
				break
			}
		}
	}
	im.mu.Unlock()
	if original == nil {
		return "", nil, errors.New("图片尚未就绪或已失效，请重新选择")
	}
	if err := im.ctx.Err(); err != nil {
		return "", nil, err
	}
	data := original.data
	if original.path != "" {
		var err error
		data, err = readEditBytes(original.path)
		if err != nil || sha256.Sum256(data) != original.hash {
			return "", nil, errors.New("工坊图片缓存已改变，请重新获取")
		}
	}
	if len(data) <= editImageLimit {
		return original.ext, data, nil
	}
	select {
	case coverDecoders <- struct{}{}:
		defer func() { <-coverDecoders }()
	case <-im.ctx.Done():
		return "", nil, im.ctx.Err()
	}
	src, format, err := decodeEditImage(data)
	if err != nil {
		return "", nil, err
	}
	return encodeEditImage(im.ctx, src, format)
}

// Count oversized encodings without keeping a second full image in memory.
type editImageBuffer struct {
	data []byte
	size int
}

func (b *editImageBuffer) Write(p []byte) (int, error) {
	b.size += len(p)
	if b.size <= editImageLimit {
		b.data = append(b.data, p...)
	}
	return len(p), nil
}

// Try the original resolution first. Never flatten transparent pixels onto
// black. Only shrink after measuring the real encoded output, preserving ratio.
func encodeEditImage(ctx context.Context, src image.Image, format string) (string, []byte, error) {
	opaque, ok := src.(interface{ Opaque() bool })
	useJPEG := ok && opaque.Opaque()
	for {
		var buf editImageBuffer
		if format != "jpeg" {
			if err := png.Encode(&buf, src); err != nil {
				return "", nil, fmt.Errorf("编码 PNG 失败：%w", err)
			}
			if buf.size <= editImageLimit {
				return ".png", buf.data, nil
			}
		}
		if useJPEG || format == "jpeg" {
			for _, quality := range []int{90, 78, 65} {
				if err := ctx.Err(); err != nil {
					return "", nil, err
				}
				buf.size, buf.data = 0, buf.data[:0]
				if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: quality}); err != nil {
					return "", nil, fmt.Errorf("编码 JPEG 失败：%w", err)
				}
				if buf.size <= editImageLimit {
					return ".jpg", buf.data, nil
				}
			}
			format = "jpeg"
		}
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		scale := 0.94 * math.Sqrt(float64(editImageLimit)/float64(buf.size))
		src = scaleEditImage(src, scale)
	}
}

// Average the covered source pixels using premultiplied color components.
func scaleEditImage(src image.Image, scale float64) image.Image {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			var r, g, b, a, count uint64
			for sy := y * h / dh; sy < (y+1)*h/dh; sy++ {
				for sx := x * w / dw; sx < (x+1)*w/dw; sx++ {
					sr, sg, sb, sa := src.At(sx, sy).RGBA()
					r, g, b, a = r+uint64(sr), g+uint64(sg), b+uint64(sb), a+uint64(sa)
					count++
				}
			}
			pos := dst.PixOffset(x, y)
			dst.Pix[pos], dst.Pix[pos+1] = byte(r/count>>8), byte(g/count>>8)
			dst.Pix[pos+2], dst.Pix[pos+3] = byte(b/count>>8), byte(a/count>>8)
		}
	}
	return dst
}
