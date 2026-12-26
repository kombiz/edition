package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/obra/edition/internal/feeds"
	"github.com/obra/edition/internal/model"
)

func offlineLeadImage(item model.StreamItem) *model.OfflineImageRef {
	if item.Kind == "article" {
		return offlineImageRef(item.ID, item.ImageURL)
	}
	for _, member := range item.Articles {
		if ref := offlineImageRef(member.ID, member.ImageURL); ref != nil {
			return ref
		}
	}
	return nil
}

// The cache key identifies the selected URL and rendering recipe. Listing a
// page never contacts an image host. Change the recipe key with the renderer.
func offlineImageRef(id int64, raw string) *model.OfflineImageRef {
	if id <= 0 || raw == "" || len(raw) > feeds.MaxIndexedURLLength {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	sum := sha256.Sum256([]byte("576x288-gray-floyd-steinberg-v1\x00" + raw))
	return &model.OfflineImageRef{ArticleID: id, Version: hex.EncodeToString(sum[:16])}
}

func offlineImageClient() *http.Client {
	// Article artwork can point anywhere, even when private feeds are allowed.
	client := feeds.NewSafeHTTPClient(5*time.Second, false)
	transport := client.Transport.(*http.Transport)
	transport.MaxResponseHeaderBytes = 64 << 10
	transport.IdleConnTimeout = 30 * time.Second
	transport.MaxIdleConns = 8
	check := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Referer")
		if req.URL.User != nil {
			return http.ErrUseLastResponse
		}
		return check(req, via)
	}
	return client
}

// WithOfflineImageTransport supplies the transport for offline image requests.
// A replacement must enforce the same destination restrictions at dial time.
func (s *StreamService) WithOfflineImageTransport(transport http.RoundTripper) *StreamService {
	if transport != nil {
		s.imageClient.Transport = transport
	}
	return s
}

// OfflineImage resolves the current lead from the article again. A stale or
// unknown reference must never trigger a publisher request.
func (s *StreamService) OfflineImage(ctx context.Context, id int64, version string) (*model.OfflineImage, error) {
	if id <= 0 || len(version) != 32 || strings.Trim(version, "0123456789abcdef") != "" {
		return nil, ErrInvalidInput
	}
	select {
	case s.imageSlots <- struct{}{}:
		defer func() { <-s.imageSlots }()
	default:
		return nil, ErrUnavailable
	}

	items := []model.StreamItem{{ID: id, Kind: "article"}}
	if err := s.hydrateLeadImages(ctx, items); err != nil {
		return nil, err
	}
	ref := offlineLeadImage(items[0])
	if ref == nil {
		return nil, ErrNotFound
	}
	if ref.Version != version {
		return nil, ErrConflict
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, items[0].ImageURL, nil)
	if err != nil {
		return nil, ErrNotFound
	}
	req.Header.Set("Accept", "image/jpeg, image/png, image/webp, image/gif")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := s.imageClient.Do(req)
	if err != nil {
		return nil, ErrNotFound
	}
	defer resp.Body.Close()
	const maxBytes = 4 << 20
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxBytes {
		return nil, ErrNotFound
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return nil, ErrNotFound
	}
	// Read dimensions before allocating any full-resolution pixel buffers.
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 ||
		config.Width*config.Height > 8<<20 {
		return nil, ErrNotFound
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	canvas := image.Rect(0, 0, config.Width, config.Height)
	if err != nil || img.Bounds().Empty() || !img.Bounds().In(canvas) {
		return nil, ErrNotFound
	}
	if img.Bounds() != canvas {
		if format != "gif" {
			return nil, ErrNotFound
		}
		// A GIF's first frame can cover only part of the logical screen.
		paper := image.NewGray(canvas)
		draw.Draw(paper, canvas, image.White, image.Point{}, draw.Src)
		draw.Draw(paper, img.Bounds(), img, img.Bounds().Min, draw.Over)
		img = paper
	}
	return renderOfflineImage(img, version), nil
}

func renderOfflineImage(src image.Image, version string) *model.OfflineImage {
	width, height := float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
	scale := min(1, 576/width, 288/height)
	w, h := max(1, int(math.Round(width*scale))), max(1, int(math.Round(height*scale)))
	rect := image.Rect(0, 0, w, h)

	// Composite transparency onto paper, then diffuse luminance error at
	// the reader's actual resolution so fine detail survives downsampling.
	gray := image.NewGray(rect)
	draw.Draw(gray, rect, image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(gray, rect, src, src.Bounds(), draw.Over, nil)
	mono := image.NewPaletted(rect, color.Palette{color.White, color.Black})
	draw.FloydSteinberg.Draw(mono, rect, gray, image.Point{})

	stride := (w + 7) / 8
	packed := make([]byte, stride*h)
	for y := range h {
		for x := range w {
			packed[y*stride+x/8] |= mono.ColorIndexAt(x, y) << (7 - x%8)
		}
	}
	return &model.OfflineImage{Width: w, Height: h, Bits: packed, Version: version}
}
