package files

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// webp64 is a 64 × 64 lossless WebP (cwebp -lossless): Go has no encoder.
var webp64, _ = base64.StdEncoding.DecodeString("UklGRjQAAABXRUJQVlA4TCgAAAAvP8APALkyRPQ/dhHR/4CCtA2YPf/GK2AEkrZ42z94MQGijj4I9P8N")

// webpVP8X wraps frame (a VP8 or VP8L chunk, header included) in an extended
// WebP whose VP8X canvas is w × h.
func webpVP8X(w, h int, frame []byte) []byte {
	x := []byte{0, 0, 0, 0, byte(w - 1), byte((w - 1) >> 8), byte((w - 1) >> 16), byte(h - 1), byte((h - 1) >> 8), byte((h - 1) >> 16)}
	body := append([]byte{'W', 'E', 'B', 'P', 'V', 'P', '8', 'X', 10, 0, 0, 0}, x...)
	body = append(body, frame...)
	out := []byte("RIFF")
	out = binary.LittleEndian.AppendUint32(out, uint32(len(body)))
	return append(out, body...)
}

// vp8lHeader is a lossless frame chunk that declares w × h and holds no
// pixels.
func vp8lHeader(w, h int) []byte {
	bits := uint32(w-1) | uint32(h-1)<<14
	chunk := append([]byte{'V', 'P', '8', 'L', 5, 0, 0, 0, 0x2f}, binary.LittleEndian.AppendUint32(nil, bits)...)
	return append(chunk, 0) // the odd chunk's pad byte
}

func webpSimple(frame []byte) []byte {
	out := []byte("RIFF")
	out = binary.LittleEndian.AppendUint32(out, uint32(4+len(frame)))
	return append(append(out, "WEBP"...), frame...)
}

func picture(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 90, 200})
		}
	}
	return img
}

func encodePNG(t testing.TB, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, picture(w, h)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeJPEG(t testing.TB, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, picture(w, h), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pngHeader is a PNG's signature and IHDR chunk (valid CRC) for w × h and
// nothing else: its header decodes, its pixels cannot.
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

// TestCheckImage: the image check of decision 5, format by format and
// bound by bound.
func TestCheckImage(t *testing.T) {
	var gifBytes bytes.Buffer
	if err := gif.Encode(&gifBytes, picture(64, 64), nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		data       []byte
		mime, slot string
		want       string // "" accepted, else the error code
	}{
		{"png logo", encodePNG(t, 64, 64), "image/png", SlotLogo, ""},
		{"jpeg logo", encodeJPEG(t, 512, 32), "image/jpeg", SlotLogo, ""},
		{"webp logo", webp64, "image/webp", SlotLogo, ""},
		{"extended webp logo", webpVP8X(64, 64, webp64[12:]), "image/webp", SlotLogo, ""},
		// The canvas is what DecodeConfig reports: a frame of another size
		// is refused before any decode.
		{"webp canvas / frame mismatch", webpVP8X(256, 256, webp64[12:]), "image/webp", SlotLogo, "invalid_image"},
		{"webp small canvas, huge frame", webpVP8X(64, 64, vp8lHeader(16000, 16000)), "image/webp", SlotLogo, "invalid_image"},
		{"webp huge frame", webpSimple(vp8lHeader(16000, 16000)), "image/webp", SlotLogo, "image_dimensions"},
		{"webp without a frame", webpSimple(nil), "image/webp", SlotLogo, "invalid_image"},
		{"logo too small", encodePNG(t, 31, 64), "image/png", SlotLogo, "image_dimensions"},
		{"logo too large", encodePNG(t, 513, 64), "image/png", SlotLogo, "image_dimensions"},
		{"banner 1500 × 500", encodeJPEG(t, 1500, 500), "image/jpeg", SlotBanner, ""},
		{"banner 1000 × 333", encodePNG(t, 1000, 333), "image/png", SlotBanner, ""},
		{"banner 900 × 300", encodePNG(t, 900, 300), "image/png", SlotBanner, ""},
		{"banner narrow", encodePNG(t, 899, 300), "image/png", SlotBanner, "image_dimensions"},
		{"banner wide", encodePNG(t, 1503, 501), "image/png", SlotBanner, "image_dimensions"},
		{"banner 2:1", encodePNG(t, 1000, 500), "image/png", SlotBanner, "image_dimensions"},
		{"banner just over 1 %", encodePNG(t, 1000, 330), "image/png", SlotBanner, "image_dimensions"},
		{"banner just within 1 %", encodePNG(t, 1000, 331), "image/png", SlotBanner, ""},
		{"a logo as a banner", encodePNG(t, 64, 64), "image/png", SlotBanner, "image_dimensions"},
		{"html named png", []byte("<!doctype html><script>alert(1)</script>"), "image/png", SlotLogo, "invalid_image"},
		{"jpeg named png", encodeJPEG(t, 64, 64), "image/png", SlotLogo, "invalid_image"},
		{"png named webp", encodePNG(t, 64, 64), "image/webp", SlotLogo, "invalid_image"},
		{"gif named png", gifBytes.Bytes(), "image/png", SlotLogo, "invalid_image"},
		{"svg type", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), "image/svg+xml", SlotLogo, "invalid_image"},
		{"truncated png", encodePNG(t, 64, 64)[:60], "image/png", SlotLogo, "invalid_image"},
		// Only the header is read before the dimensions are refused: this
		// file has no pixels at all, so a full decode would say invalid_image.
		{"20000 × 20000 header", pngHeader(20000, 20000), "image/png", SlotLogo, "image_dimensions"},
		{"20000 × 20000 banner header", pngHeader(20000, 20000), "image/png", SlotBanner, "image_dimensions"},
		{"in-bounds header without pixels", pngHeader(64, 64), "image/png", SlotLogo, "invalid_image"},
	} {
		err := checkImage(tc.data, tc.mime, tc.slot)
		got := ""
		if err != nil {
			got = err.Error()
			switch err {
			case errInvalidImage:
				got = "invalid_image"
			case errImageDimensions:
				got = "image_dimensions"
			}
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// fakeStore records nothing; PresignMedia goes through a real S3 signer.
type signOnly struct {
	Store
	s3 *S3
}

func (s signOnly) PresignMedia(key string, at time.Time, ttl time.Duration, cc string) string {
	return s.s3.PresignMedia(key, at, ttl, cc)
}

// TestMediaURL: the URL is signed at the start of the UTC hour (the same all
// hour, a new one the next), lives 2 h and carries the Cache-Control.
func TestMediaURL(t *testing.T) {
	s3, err := NewS3(S3Config{Endpoint: "http://storage.test", Bucket: "b", Region: "auto", AccessKeyID: "k", SecretAccessKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	s := New(nil, signOnly{s3: s3}, Limits{})
	org, id := uuid.New(), uuid.New()
	at := func(h, m int) { s.SetClock(func() time.Time { return time.Date(2026, 11, 27, h, m, 7, 0, time.UTC) }) }
	at(10, 1)
	first := *s.OrgMediaURL(org, &id)
	at(10, 59)
	if again := *s.OrgMediaURL(org, &id); again != first {
		t.Errorf("same hour, another URL:\n%s\n%s", first, again)
	}
	at(11, 0)
	if next := *s.OrgMediaURL(org, &id); next == first {
		t.Error("the next hour kept the URL")
	}
	u, err := url.Parse(first)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("X-Amz-Date") != "20261127T100000Z" || q.Get("X-Amz-Expires") != "7200" ||
		q.Get("response-cache-control") != "private, max-age=3600" || u.Path != "/b/orgs/"+org.String()+"/"+id.String() {
		t.Errorf("url %s", first)
	}
	if !strings.Contains(*s.ProfessorMediaURL(org, &id), "/b/professors/"+org.String()+"/") {
		t.Error("professor key")
	}
	if s.OrgMediaURL(org, nil) != nil || New(nil, nil, Limits{}).OrgMediaURL(org, &id) != nil || (*Service)(nil).OrgMediaURL(org, &id) != nil {
		t.Error("a URL for an empty slot, without storage or without a service")
	}

	// The fallback: class, else course, else none; from set with its URL.
	course := uuid.New()
	m := s.ClassMedia(org, nil, &id, uuid.New(), &course, nil)
	if m.LogoURL == nil || *m.LogoFrom != "course" || m.BannerURL == nil || *m.BannerFrom != "class" {
		t.Errorf("fallback %+v", m)
	}
	if m := s.ClassMedia(org, nil, nil, uuid.New(), nil, nil); m.LogoURL != nil || m.LogoFrom != nil || m.BannerURL != nil || m.BannerFrom != nil {
		t.Errorf("none %+v", m)
	}
	if m := New(nil, nil, Limits{}).ClassMedia(org, &id, &id, uuid.New(), nil, nil); m.LogoFrom != nil || m.BannerFrom != nil {
		t.Errorf("no storage %+v", m)
	}
}
