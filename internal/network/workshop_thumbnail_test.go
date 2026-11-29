package network

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const nativeThumbnailFixtureURL = "https://images.steamusercontent.com/ugc/18103302877366585120/5D1BCA74A0217F17C21743CA242B53278868D0D9/"

type nativeThumbnailRoundTrip func(*http.Request) (*http.Response, error)

func (f nativeThumbnailRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func nativeThumbnailGIF(t *testing.T) []byte {
	t.Helper()
	bounds := image.Rect(0, 0, 16, 9)
	palette := color.Palette{color.Black, color.White}
	first := image.NewPaletted(bounds, palette)
	second := image.NewPaletted(bounds, palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	animated := &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{5, 10}, LoopCount: 0}
	var encoded bytes.Buffer
	if err := gif.EncodeAll(&encoded, animated); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func TestNativeWorkshopThumbnailPreservesGIFAndUsesOneRequest(t *testing.T) {
	data := nativeThumbnailGIF(t)
	for _, length := range []int64{int64(len(data)), -1} {
		t.Run(strconv.FormatInt(length, 10), func(t *testing.T) {
			proxy := newWorkshopThumbnailProxy(nil)
			calls := 0
			proxy.client.Transport = nativeThumbnailRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != nativeThumbnailFixtureURL+"?"+workshopThumbnailCDNQuery ||
					r.Method != http.MethodGet || r.Header.Get("Range") != "" || r.Header.Get("Accept-Encoding") != "identity" {
					t.Fatalf("unexpected upstream request: %s %s %v", r.Method, r.URL, r.Header)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data)),
					Header: http.Header{"Content-Type": {"application/octet-stream"}}, ContentLength: length}, nil
			})
			localURL, err := url.Parse(proxy.url(1234, strings.TrimSuffix(nativeThumbnailFixtureURL, "/"), true))
			if err != nil || localURL.Path != "/thumbnail" || localURL.Query().Get("preferred") != "1" {
				t.Fatalf("unexpected local URL: %v, %v", localURL, err)
			}
			r := httptest.NewRecorder()
			proxy.serve(r, httptest.NewRequest(http.MethodGet, localURL.String(), nil))
			if calls != 1 || r.Code != http.StatusOK || r.Header().Get("Content-Type") != "image/gif" ||
				r.Header().Get("Content-Length") != strconv.Itoa(len(data)) || !bytes.Equal(r.Body.Bytes(), data) {
				t.Fatalf("raw GIF response changed: calls=%d status=%d headers=%v equal=%v", calls, r.Code, r.Header(), bytes.Equal(r.Body.Bytes(), data))
			}
			if r.Header().Get("Cache-Control") != "private, max-age=3600" || r.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("missing private cache or MIME protection: %v", r.Header())
			}
			decoded, err := gif.DecodeAll(r.Body)
			if err != nil || decoded.LoopCount != 0 || len(decoded.Image) != 2 || decoded.Delay[1] != 10 {
				t.Fatalf("GIF frames or loop changed: %+v, %v", decoded, err)
			}
		})
	}
}

func TestNativeWorkshopThumbnailRejectsUntrustedURLsBeforeFetch(t *testing.T) {
	proxy := newWorkshopThumbnailProxy(nil)
	proxy.client.Transport = nativeThumbnailRoundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("invalid request reached upstream: %s", r.URL)
		return nil, nil
	})
	for _, source := range []string{
		"http" + strings.TrimPrefix(nativeThumbnailFixtureURL, "https"),
		strings.Replace(nativeThumbnailFixtureURL, "images.steamusercontent.com", "images.steamusercontent.com.invalid", 1),
		strings.Replace(nativeThumbnailFixtureURL, "images.steamusercontent.com", "images.steamusercontent.com:443", 1),
		strings.Replace(nativeThumbnailFixtureURL, "/ugc/", "/ugc/%2e%2e/", 1),
		nativeThumbnailFixtureURL + "?size=256",
		nativeThumbnailFixtureURL + "#section",
	} {
		if got := proxy.url(1234, source, false); got != "" {
			t.Errorf("issued URL for invalid source %q: %s", source, got)
		}
	}
	valid := proxy.url(1234, nativeThumbnailFixtureURL, false)
	for _, tc := range []struct {
		method, target string
		want           int
	}{
		{http.MethodGet, strings.Replace(valid, "127.0.0.1", "localhost", 1), http.StatusNotFound},
		{http.MethodGet, strings.Replace(valid, proxy.token, "bad", 1), http.StatusNotFound},
		{http.MethodPost, valid, http.StatusMethodNotAllowed},
		{http.MethodGet, valid + "&url=duplicate", http.StatusBadRequest},
		{http.MethodGet, valid + "&preferred=invalid", http.StatusBadRequest},
		{http.MethodGet, valid + "&extra=value", http.StatusBadRequest},
	} {
		r := httptest.NewRecorder()
		proxy.serve(r, httptest.NewRequest(tc.method, tc.target, nil))
		if r.Code != tc.want {
			t.Errorf("%s %s got %d, want %d", tc.method, tc.target, r.Code, tc.want)
		}
	}
}

func TestNativeWorkshopThumbnailRejectsRedirectAndInvalidMedia(t *testing.T) {
	gifData := nativeThumbnailGIF(t)
	var oversizedPixels bytes.Buffer
	if err := png.Encode(&oversizedPixels, image.NewGray(image.Rect(0, 0, workshopThumbnailFrameEdge+1, 1))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		status int
		length int64
		data   []byte
		header http.Header
	}{
		{"redirect", http.StatusFound, 0, nil, http.Header{"Location": {"https://invalid.test/redirect"}}},
		{"bad magic", http.StatusOK, 4, []byte("HTML"), nil},
		{"bad dimensions", http.StatusOK, int64(oversizedPixels.Len()), oversizedPixels.Bytes(), nil},
		{"oversized but invalid", http.StatusOK, workshopThumbnailMaxBytes + 1, []byte("HTML"), nil},
		{"interrupted small body", http.StatusOK, int64(len(gifData)) + 1, gifData, nil},
		{"encoded response", http.StatusOK, int64(len(gifData)), gifData, http.Header{"Content-Encoding": {"gzip"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy := newWorkshopThumbnailProxy(nil)
			calls := 0
			proxy.client.Transport = nativeThumbnailRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: tc.status, ContentLength: tc.length, Header: tc.header,
					Body: io.NopCloser(bytes.NewReader(tc.data))}, nil
			})
			r := httptest.NewRecorder()
			proxy.serve(r, httptest.NewRequest(http.MethodGet, proxy.url(1234, nativeThumbnailFixtureURL, false), nil))
			if calls != 1 || r.Code != http.StatusBadGateway || strings.HasPrefix(r.Header().Get("Content-Type"), "image/") {
				t.Fatalf("unexpected response: calls=%d status=%d headers=%v", calls, r.Code, r.Header())
			}
		})
	}
}

func TestNativeWorkshopThumbnailFirstFrameUsesOneBoundedStream(t *testing.T) {
	small := nativeThumbnailGIF(t)

	bounds := image.Rect(0, 0, 500, 250)
	palette := color.Palette{color.Black, color.White}
	first := image.NewPaletted(bounds, palette)
	second := image.NewPaletted(bounds, palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	var large bytes.Buffer
	if err := gif.EncodeAll(&large, &gif.GIF{
		Image: []*image.Paletted{first, second}, Delay: []int{5, 10}, LoopCount: 0,
	}); err != nil {
		t.Fatal(err)
	}
	tail := make([]byte, workshopThumbnailMaxBytes+2)
	oversizedSmall := append(bytes.Clone(small), tail...)
	oversizedLarge := append(bytes.Clone(large.Bytes()), tail...)
	for _, tc := range []struct {
		name    string
		data    []byte
		length  int64
		size    image.Point
		maxRead int
	}{
		{"advertised byte limit", oversizedSmall, int64(len(oversizedSmall)), image.Pt(16, 9), 4096},
		{"unknown byte limit", oversizedSmall, -1, image.Pt(16, 9), workshopThumbnailMaxBytes + 1},
		{"known pixel limit", large.Bytes(), int64(large.Len()), image.Pt(256, 128), 4096},
		{"unknown pixel limit", oversizedLarge, -1, image.Pt(256, 128), 4096},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy := newWorkshopThumbnailProxy(nil)
			calls := 0
			input := bytes.NewReader(tc.data)
			proxy.client.Transport = nativeThumbnailRoundTrip(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{
					StatusCode: http.StatusOK, Body: io.NopCloser(input), ContentLength: tc.length,
				}, nil
			})
			req := httptest.NewRequest(http.MethodGet, proxy.url(1234, nativeThumbnailFixtureURL, false), nil)
			r := httptest.NewRecorder()
			proxy.serve(r, req)
			if r.Code != http.StatusOK || r.Header().Get("Content-Type") != "image/png" {
				t.Fatalf("static thumbnail failed: status=%d headers=%v body=%q", r.Code, r.Header(), r.Body)
			}
			data := r.Body.Bytes()
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil || img.Bounds().Size() != tc.size {
				t.Fatalf("wrong PNG, expected %v: %v %v", tc.size, img, err)
			}
			black := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA)
			if black != (color.NRGBA{A: 255}) {
				t.Fatalf("PNG used something other than the first frame: %v", black)
			}
			read := len(tc.data) - input.Len()
			if calls != 1 || read <= 0 || read > tc.maxRead {
				t.Fatalf("first-frame read exceeded budget: requests=%d bytes=%d max=%d", calls, read, tc.maxRead)
			}
			cached := httptest.NewRecorder()
			proxy.serve(cached, req.Clone(context.Background()))
			if calls != 1 || cached.Code != http.StatusOK || !bytes.Equal(cached.Body.Bytes(), data) {
				t.Errorf("repeat request did not reuse a complete static frame: requests=%d status=%d", calls, cached.Code)
			}
		})
	}
}

func TestNativeWorkshopThumbnailFirstFrameReadCap(t *testing.T) {
	gifData := nativeThumbnailGIF(t)
	paletteEnd := 13
	if gifData[10]&0x80 != 0 {
		paletteEnd += 3 * (2 << (gifData[10] & 7))
	}
	var data bytes.Buffer
	data.Write(gifData[:paletteEnd])
	data.Write([]byte{0x21, 0xfe}) // Comment sub-blocks before the first frame.
	for data.Len() <= workshopThumbnailFrameBytes {
		data.WriteByte(255)
		data.Write(make([]byte, 255))
	}
	data.WriteByte(0)
	data.Write(gifData[paletteEnd:])

	proxy := newWorkshopThumbnailProxy(nil)
	input := bytes.NewReader(data.Bytes())
	proxy.client.Transport = nativeThumbnailRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Body: io.NopCloser(input), ContentLength: workshopThumbnailMaxBytes + 1,
		}, nil
	})
	r := httptest.NewRecorder()
	proxy.serve(r, httptest.NewRequest(http.MethodGet, proxy.url(1234, nativeThumbnailFixtureURL, false), nil))
	if read := data.Len() - input.Len(); read != workshopThumbnailFrameBytes || r.Code != http.StatusBadGateway {
		t.Fatalf("bounded decode should reject without exposing partial data: bytes=%d status=%d", read, r.Code)
	}
}

type nativeThumbnailWaitingBody struct {
	prefix   *bytes.Reader
	ctx      context.Context
	canceled bool
}

func (b *nativeThumbnailWaitingBody) Read(p []byte) (int, error) {
	if b.prefix.Len() > 0 {
		return b.prefix.Read(p)
	}
	<-b.ctx.Done()
	b.canceled = true
	return 0, b.ctx.Err()
}

func (*nativeThumbnailWaitingBody) Close() error { return nil }

func TestNativeWorkshopThumbnailFirstFrameTimeoutCancelsStream(t *testing.T) {
	data := nativeThumbnailGIF(t)
	paletteEnd := 13
	if data[10]&0x80 != 0 {
		paletteEnd += 3 * (2 << (data[10] & 7))
	}
	proxy := newWorkshopThumbnailProxy(nil)
	var body *nativeThumbnailWaitingBody
	proxy.client.Transport = nativeThumbnailRoundTrip(func(req *http.Request) (*http.Response, error) {
		body = &nativeThumbnailWaitingBody{prefix: bytes.NewReader(data[:paletteEnd]), ctx: req.Context()}
		return &http.Response{
			StatusCode: http.StatusOK, Body: body, ContentLength: workshopThumbnailMaxBytes + 1,
		}, nil
	})
	r := httptest.NewRecorder()
	proxy.serve(r, httptest.NewRequest(http.MethodGet, proxy.url(1234, nativeThumbnailFixtureURL, false), nil))
	if r.Code != http.StatusBadGateway || body == nil || !body.canceled || strings.HasPrefix(r.Header().Get("Content-Type"), "image/") {
		t.Fatalf("timed-out first frame should cancel upstream without serving an image: status=%d headers=%v", r.Code, r.Header())
	}
}
