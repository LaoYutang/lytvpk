package network

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"testing"
)

func TestWorkshopMCPImageUsesPreferredIPAndFallsBack(t *testing.T) {
	const source = "https://images.steamusercontent.com/ugc/123456/0123456789012345678901234567890123456789/"
	const preferredIP = "23.59.72.59"
	fixture := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	fixture.SetNRGBA(30, 30, color.NRGBA{R: 200, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, fixture); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name         string
		preferredErr error
		wantIPs      []string
	}{
		{name: "preferred", wantIPs: []string{preferredIP}},
		{name: "fallback", preferredErr: errors.New("dial timed out"), wantIPs: []string{preferredIP, ""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			proxy := newWorkshopThumbnailProxy(nil)
			var usedIPs []string
			fetch := func(_ context.Context, target *url.URL, ip string) (*http.Response, error) {
				usedIPs = append(usedIPs, ip)
				if target.Hostname() != "images.steamusercontent.com" || target.Query().Get("imw") != "256" {
					t.Fatalf("unexpected target %s", target)
				}
				if ip != "" && test.preferredErr != nil {
					return nil, test.preferredErr
				}
				return &http.Response{
					StatusCode:    http.StatusOK,
					Body:          io.NopCloser(bytes.NewReader(encoded.Bytes())),
					ContentLength: int64(encoded.Len()),
				}, nil
			}
			data, mime, err := proxy.fetchMCPImage(context.Background(), source, preferredIP, 256, fetch)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(usedIPs, test.wantIPs) || mime != "image/png" {
				t.Fatalf("fetches = %v, MIME = %s", usedIPs, mime)
			}
			result, err := png.Decode(bytes.NewReader(data))
			if err != nil || result.Bounds().Dx() != 256 || result.Bounds().Dy() != 128 {
				t.Fatalf("unexpected resized image: %v, %v", result, err)
			}
		})
	}
}

func TestWorkshopMCPImageRejectsUnsafeSourceAndAddresses(t *testing.T) {
	proxy := newWorkshopThumbnailProxy(nil)
	fetch := func(_ context.Context, _ *url.URL, _ string) (*http.Response, error) {
		t.Fatal("unsafe source was fetched")
		return nil, nil
	}
	if _, _, err := proxy.fetchMCPImage(context.Background(), "https://localhost/ugc/12345/0123456789012345678901234567890123456789/", "", 256, fetch); err == nil {
		t.Fatal("unsafe image source was accepted")
	}
	for _, value := range []string{"127.0.0.1", "10.0.0.7", "100.80.0.3", "169.254.169.254", "::1", "::ffff:127.0.0.1", "2001:db8::8"} {
		if isPublicWorkshopIP(netip.MustParseAddr(value)) {
			t.Errorf("unsafe address accepted: %s", value)
		}
	}
	if !isPublicWorkshopIP(netip.MustParseAddr("23.59.72.59")) {
		t.Fatal("public Steam CDN address was rejected")
	}
}
