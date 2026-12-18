package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const coverIOSource = "https://images.steamusercontent.com/ugc/123/abc/?imw=1920"

func coverIOClient(transport workshopRoundTripFunc) workshopTransferClient {
	return workshopTransferClient{Client: &http.Client{Transport: transport, Timeout: time.Nanosecond}}
}

func coverIOResponse(reader io.Reader, length int64) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(reader), Header: make(http.Header), ContentLength: length}
}

func coverIOPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFetchCoverSingleRequestAndLocalPreview(t *testing.T) {
	data := coverIOPNG(t, 1280, 720)
	for _, length := range []int64{int64(len(data)), -1} {
		t.Run(strconv.FormatInt(length, 10), func(t *testing.T) {
			dir := t.TempDir()
			requests := 0
			client := coverIOClient(func(req *http.Request) (*http.Response, error) {
				requests++
				if req.URL.String() != coverIOSource || req.Method != http.MethodGet || req.Header.Get("Accept-Encoding") != "identity" {
					t.Fatalf("unexpected cover request: %v", req)
				}
				if _, ok := req.Context().Deadline(); ok {
					t.Fatal("fixed deadline on a cover request")
				}
				resp := coverIOResponse(bytes.NewReader(data), length)
				resp.Header.Set("Content-Type", "image/jpeg")
				return resp, nil
			})
			var last int64
			path, err := client.fetchCover(t.Context(), coverIOSource, dir, func(done, total int64) {
				if done < last || total != max(0, length) {
					t.Errorf("progress %d/%d after %d", done, total, last)
				}
				last = done
			})
			if err != nil || filepath.Dir(path) != dir || filepath.Ext(path) != ".png" || last != int64(len(data)) {
				t.Fatalf("path=%q downloaded=%d err=%v", path, last, err)
			}
			if err := validateStagedCover(path); err != nil {
				t.Fatal(err)
			}
			url, err := coverDataURL(path)
			if err != nil || !strings.HasPrefix(url, "data:image/png;base64,") {
				t.Fatalf("invalid local preview: %v", err)
			}
			small, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/png;base64,"))
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(small))
			if err != nil || cfg.Width != 320 || cfg.Height != 180 {
				t.Fatalf("preview size %dx%d, err=%v", cfg.Width, cfg.Height, err)
			}
			if original, err := os.ReadFile(path); err != nil || !bytes.Equal(original, data) || requests != 1 {
				t.Fatalf("original changed or re-fetched; requests=%d err=%v", requests, err)
			}
		})
	}
}

func TestFetchCoverRejectsInvalidSourcesAndRedactsURL(t *testing.T) {
	calls := 0
	client := coverIOClient(func(req *http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("request to " + req.URL.String())
	})
	for _, source := range []string{
		"http://127.0.0.1:8123/proxy?token=abc", "https://other.invalid/ugc/123/abc/",
		"http://images.steamusercontent.com/ugc/1/a/", "https://user@images.steamusercontent.com/ugc/",
		"https://images.steamusercontent.com:8080/ugc/1/", "https://images.steamusercontent.com/",
	} {
		if _, err := client.fetchCover(t.Context(), source, t.TempDir(), nil); err == nil || calls != 0 {
			t.Fatalf("accepted %q: calls=%d err=%v", source, calls, err)
		}
	}
	if _, err := client.fetchCover(t.Context(), coverIOSource+"&token=secret", t.TempDir(), nil); err == nil || strings.Contains(err.Error(), "secret") || calls != 1 {
		t.Fatalf("remote error not sanitized: %v", err)
	}
}

func TestFetchCoverLargeOriginalWithUnknownLength(t *testing.T) {
	// A full cover can be larger than the workshop list's 8 MiB thumbnail
	// budget. Serve it as a stream with no HEAD or Content-Length.
	var original bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&original, image.NewNRGBA(image.Rect(0, 0, 2048, 1200))); err != nil {
		t.Fatal(err)
	}
	if original.Len() <= 8<<20 {
		t.Fatal("fixture is too small")
	}
	client := coverIOClient(func(*http.Request) (*http.Response, error) {
		return coverIOResponse(bytes.NewReader(original.Bytes()), -1), nil
	})
	var downloaded int64
	path, err := client.fetchCover(t.Context(), coverIOSource, t.TempDir(), func(done, total int64) {
		if total != 0 {
			t.Errorf("unexpected total %d", total)
		}
		downloaded = done
	})
	if err != nil || downloaded != int64(original.Len()) {
		t.Fatalf("downloaded=%d, err=%v", downloaded, err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, original.Bytes()) {
		t.Fatalf("cover was modified during transfer: %v", err)
	}
}

func TestFetchCoverRejectsBrokenOrExcessiveData(t *testing.T) {
	good := coverIOPNG(t, 10, 10)
	oversize := coverIOPNG(t, coverMaxEdge+1, 1)
	oversizeGIF := []byte("GIF89a\x00\x20\x00\x20\x00\x00\x00")
	for _, tc := range []struct {
		name    string
		payload []byte
		length  int64
		want    error
	}{
		{"html", []byte("<html>service unavailable</html>"), -1, errCoverInvalid},
		{"broken PNG", good[:len(good)-8], -1, errCoverInvalid},
		{"missing bytes", good, int64(len(good) + 42), nil},
		{"oversize length", good, coverMaxBytes + 1, errCoverTooLarge},
		{"oversize edge", oversize, -1, errCoverDimensions},
		{"oversize pixels", oversizeGIF, -1, errCoverDimensions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			client := coverIOClient(func(*http.Request) (*http.Response, error) {
				return coverIOResponse(bytes.NewReader(tc.payload), tc.length), nil
			})
			if path, err := client.fetchCover(t.Context(), coverIOSource, dir, nil); path != "" || err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("path=%q err=%v", path, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("failed cover left staging files: %v %v", entries, err)
			}
		})
	}
}

// A server without Content-Length must not be able to stream indefinitely.
type coverZeroReader struct{}

func (coverZeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestFetchCoverUnknownLengthBounded(t *testing.T) {
	dir := t.TempDir()
	head := coverIOPNG(t, 12, 14)
	flood := &io.LimitedReader{R: coverZeroReader{}, N: 2 * coverMaxBytes}
	client := coverIOClient(func(*http.Request) (*http.Response, error) {
		return coverIOResponse(io.MultiReader(bytes.NewReader(head), flood), -1), nil
	})
	_, err := client.fetchCover(t.Context(), coverIOSource, dir, nil)
	if !errors.Is(err, errCoverTooLarge) || flood.N != coverMaxBytes+int64(len(head))-1 {
		t.Fatalf("unbounded body: remaining=%d err=%v", flood.N, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("temporary file leaked: %v %v", entries, err)
	}
}

type coverIOReader func([]byte) (int, error)

func (read coverIOReader) Read(p []byte) (int, error) { return read(p) }

func TestFetchCoverProgressCanOutliveIdleLimit(t *testing.T) {
	dir := t.TempDir()
	data := coverIOPNG(t, 16, 16)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		reader := bytes.NewReader(data)
		client := coverIOClient(func(req *http.Request) (*http.Response, error) {
			return coverIOResponse(coverIOReader(func(p []byte) (int, error) {
				time.Sleep(coverIdleTimeout / 3)
				if err := req.Context().Err(); err != nil {
					return 0, err
				}
				return reader.Read(p[:min(2, len(p))])
			}), -1), nil
		})
		var events int
		_, err := client.fetchCover(t.Context(), coverIOSource, dir, func(done, total int64) { events++ })
		if err != nil || events < 4 || time.Since(start) <= coverIdleTimeout {
			t.Fatalf("progressing cover timed out: events=%d elapsed=%s err=%v", events, time.Since(start), err)
		}
	})
}

func TestFetchCoverCancellationAndIdle(t *testing.T) {
	head := coverIOPNG(t, 10, 10)
	for _, stalled := range []bool{true, false} {
		t.Run(strconv.FormatBool(stalled), func(t *testing.T) {
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				client := coverIOClient(func(req *http.Request) (*http.Response, error) {
					body := io.MultiReader(bytes.NewReader(head), coverIOReader(func(p []byte) (int, error) {
						if !stalled {
							cancel()
						}
						<-req.Context().Done()
						return 0, req.Context().Err()
					}))
					return coverIOResponse(body, -1), nil
				})
				want := context.Canceled
				if stalled {
					want = errCoverIdle
				}
				if _, err := client.fetchCover(ctx, coverIOSource, dir, nil); !errors.Is(err, want) {
					t.Fatalf("expected %v got %v", want, err)
				}
				if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
					t.Fatalf("temporary file leaked: %v %v", entries, err)
				}
			})
		})
	}
}

func TestStagedCoverValidation(t *testing.T) {
	dir := t.TempDir()
	frame := image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.Black, color.White})
	var animation, photo bytes.Buffer
	if err := gif.EncodeAll(&animation, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&photo, frame, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		payload []byte
		valid   bool
	}{
		{"valid.gif", animation.Bytes(), true},
		{"missing-trailer.gif", animation.Bytes()[:animation.Len()-1], false},
		{"valid.jpg", photo.Bytes(), true},
		{"wrong-format.png", photo.Bytes(), false},
		{"truncated.jpg", photo.Bytes()[:photo.Len()-12], false},
	} {
		path := filepath.Join(dir, tc.name)
		if err := os.WriteFile(path, tc.payload, 0600); err != nil {
			t.Fatal(err)
		}
		if err := validateStagedCover(path); (err == nil) != tc.valid {
			t.Fatalf("file=%s valid=%v err=%v", tc.name, tc.valid, err)
		}
	}
	if _, err := coverDataURL(dir); err == nil {
		t.Fatal("accepted directory as local image")
	}
}
