package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vpk-manager/internal/network"
)

const (
	coverMaxBytes    = 32 << 20
	coverMaxEdge     = 8192
	coverMaxPixels   = 16 << 20
	coverPreviewEdge = 320
	coverIdleTimeout = 60 * time.Second
)

var (
	errCoverInvalid    = errors.New("封面不是完整有效的 JPEG、PNG 或 GIF 图片")
	errCoverTooLarge   = errors.New("封面文件超过 32 MB")
	errCoverDimensions = errors.New("封面尺寸或动画帧数超过安全限制")
	errCoverIdle       = errors.New("封面下载长时间无响应，请重试")
	// Download workers and requests for existing on-disk covers share this limit.
	coverDecoders = make(chan struct{}, 2)
)

// Reset on each upstream read, including short reads while sniffing the
// header. Decoding and publication happen after the idle timer stops.
type coverBodyReader struct {
	io.Reader
	idle *time.Timer
}

func (body coverBodyReader) Read(p []byte) (int, error) {
	n, err := body.Reader.Read(p)
	if n > 0 {
		body.idle.Reset(coverIdleTimeout)
	}
	return n, err
}

// fetchCover borrows the attempt's transport only. A single GET supplies both
// the progress and the original image. Never follow redirects or use the
// WebView's preview URL, session proxy, or thumbnail cache.
func (client workshopTransferClient) fetchCover(ctx context.Context, sourceURL, tempDir string, progress func(downloaded, total int64)) (string, error) {
	if !network.IsWorkshopImageURL(sourceURL) || !isWorkshopMCPDownloadURL(sourceURL) {
		return "", errors.New("封面地址不受支持")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return "", errors.New("封面地址无效")
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Referer", "https://steamcommunity.com/")
	client.Client = &http.Client{
		Transport:     client.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	// Stop a stalled connection, never a long download making progress.
	idle := time.AfterFunc(coverIdleTimeout, func() { cancel(errCoverIdle) })
	defer idle.Stop()
	resp, err := client.Do(req)
	if err != nil {
		return "", coverTransferError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("封面下载失败（HTTP %d）", resp.StatusCode)
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
		return "", errors.New("不支持的封面传输编码")
	}
	if resp.ContentLength > coverMaxBytes {
		return "", errCoverTooLarge
	}
	total := max(0, resp.ContentLength)
	if progress != nil {
		progress(0, total)
	}
	idle.Reset(coverIdleTimeout)
	body := bufio.NewReader(coverBodyReader{Reader: io.LimitReader(resp.Body, coverMaxBytes+1), idle: idle})
	header, err := body.Peek(10)
	if err == io.EOF {
		return "", errCoverInvalid
	}
	if err != nil {
		return "", coverTransferError(ctx, err)
	}
	var ext string
	switch http.DetectContentType(header) {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/gif":
		ext = ".gif"
	default:
		return "", errCoverInvalid
	}

	file, err := os.CreateTemp(tempDir, ".cover-*"+ext)
	if err != nil {
		return "", fmt.Errorf("创建封面暂存文件失败：%w", err)
	}
	path := file.Name()
	keep := false
	defer func() {
		if !keep {
			file.Close()
			os.Remove(path)
		}
	}()
	var downloaded, reported int64
	lastReport := time.Now()
	buf := make([]byte, 64<<10)
	for {
		if err := context.Cause(ctx); err != nil {
			return "", err
		}
		n, readErr := body.Read(buf)
		if n > 0 {
			downloaded += int64(n)
			if downloaded > coverMaxBytes {
				return "", errCoverTooLarge
			}
			if _, err := file.Write(buf[:n]); err != nil {
				return "", fmt.Errorf("写入封面失败：%w", err)
			}
			if progress != nil && (reported == 0 || time.Since(lastReport) >= 100*time.Millisecond) {
				progress(downloaded, total)
				lastReport, reported = time.Now(), downloaded
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", coverTransferError(ctx, readErr)
		}
	}
	idle.Stop()
	if total > 0 && downloaded != total {
		return "", errors.New("封面下载不完整")
	}
	if progress != nil && reported != downloaded {
		progress(downloaded, total)
	}
	if err := file.Sync(); err != nil {
		return "", fmt.Errorf("保存封面失败：%w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("关闭封面文件失败：%w", err)
	}
	if _, err := readCover(ctx, path, false); err != nil {
		return "", err
	}
	keep = true
	return path, nil
}

func coverTransferError(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if errors.Is(err, errDownloadProxy) {
		return err
	}
	// A net/http error may contain a signed URL. Do not expose it to the UI.
	return errors.New("封面下载中断，请重试")
}

func validateStagedCover(path string) error {
	_, err := readCover(context.Background(), path, false)
	return err
}

// Decode from the same bounded byte slice that supplied the dimensions, even
// if a local file changes while it is being read. Keep the worker slot until
// the full-size image has been discarded.
func readCover(ctx context.Context, path string, preview bool) (image.Image, error) {
	select {
	case coverDecoders <- struct{}{}:
		defer func() { <-coverDecoders }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, errCoverInvalid
	}
	if info.Size() > coverMaxBytes {
		return nil, errCoverTooLarge
	}
	file, err := openCoverFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Size() != info.Size() {
		return nil, errCoverInvalid
	}
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(file, data); err != nil {
		return nil, err
	}
	input := bytes.NewReader(data)
	cfg, format, err := image.DecodeConfig(input)
	if err != nil || (format != "png" && format != "jpeg" && format != "gif") {
		return nil, errCoverInvalid
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !preview && ext != "."+format && !(format == "jpeg" && ext == ".jpg") {
		return nil, errCoverInvalid
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || max(cfg.Width, cfg.Height) > coverMaxEdge || cfg.Width*cfg.Height > coverMaxPixels {
		return nil, errCoverDimensions
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var src image.Image
	if format == "gif" {
		src, err = decodeCoverGIF(data)
	} else {
		src, _, err = image.Decode(bytes.NewReader(data))
		if err != nil {
			err = errCoverInvalid
		}
	}
	if cause := context.Cause(ctx); cause != nil {
		return nil, cause
	}
	if err != nil || !preview {
		return nil, err
	}
	return coverStill(src, cfg), nil
}

// gif.Decode only checks the first frame, but gif.DecodeAll keeps every
// frame in memory. Bound both frame count and aggregate pixels up front.
func decodeCoverGIF(data []byte) (image.Image, error) {
	r := bytes.NewReader(data)
	if _, err := gif.DecodeConfig(r); err != nil {
		return nil, errCoverInvalid
	}
	var frames, pixels int
	for {
		tag, err := r.ReadByte()
		if err != nil {
			return nil, errCoverInvalid
		}
		switch tag {
		case 0x3b: // trailer
			animation, err := gif.DecodeAll(bytes.NewReader(data))
			if err != nil || len(animation.Image) == 0 {
				return nil, errCoverInvalid
			}
			return animation.Image[0], nil
		case 0x21: // extension label, followed by data sub-blocks
			label, err := r.ReadByte()
			if err != nil || r.Len() == 0 {
				return nil, errCoverInvalid
			}
			// Reject malformed fixed-size extensions before walking sub-blocks.
			length := data[len(data)-r.Len()]
			if (label == 0x01 && length != 12) || (label == 0xf9 && length != 4) || (label == 0xff && length == 0) {
				return nil, errCoverInvalid
			}
		case 0x2c: // image descriptor, optional local palette and LZW code size
			var desc [9]byte
			if _, err := io.ReadFull(r, desc[:]); err != nil {
				return nil, errCoverInvalid
			}
			w, h := int(desc[4])|int(desc[5])<<8, int(desc[6])|int(desc[7])<<8
			if w == 0 || h == 0 || w > coverMaxEdge || h > coverMaxEdge {
				return nil, errCoverDimensions
			}
			frames++
			pixels += w * h
			if frames > 1024 || pixels > 64<<20 {
				return nil, errCoverDimensions
			}
			if desc[8]&0x80 != 0 {
				r.Seek(int64(6)<<(desc[8]&7), io.SeekCurrent)
			}
			if _, err := r.ReadByte(); err != nil {
				return nil, errCoverInvalid
			}
		default:
			return nil, errCoverInvalid
		}
		for {
			n, err := r.ReadByte()
			if err != nil {
				return nil, errCoverInvalid
			}
			if n == 0 {
				break
			}
			r.Seek(int64(n), io.SeekCurrent)
		}
	}
}

// Only a small still from the local file crosses the Wails boundary. The
// original (including any animation) remains unchanged on disk.
func coverStill(src image.Image, cfg image.Config) image.Image {
	edge := max(coverPreviewEdge, cfg.Width, cfg.Height)
	w, h := max(1, cfg.Width*coverPreviewEdge/edge), max(1, cfg.Height*coverPreviewEdge/edge)
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			p := image.Pt((2*x+1)*cfg.Width/(2*w), (2*y+1)*cfg.Height/(2*h))
			if p.In(src.Bounds()) {
				dst.Set(x, y, src.At(p.X, p.Y))
			}
		}
	}
	return dst
}

func coverDataURL(path string) (string, error) {
	still, err := readCover(context.Background(), path, true)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, still); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
