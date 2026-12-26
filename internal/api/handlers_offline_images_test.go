package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math/bits"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/service"
)

func TestOfflineLeadImages(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid/rss", "Harbor")
	topic := app.seedTopic(t, ctx, "coast", "Coast")
	a := app.seedArticle(t, ctx, f, "a", time.Now().Add(-time.Hour), false)
	b := app.seedArticle(t, ctx, f, "b", time.Now(), false)
	c := app.seedArticle(t, ctx, f, "c", time.Now(), false)
	group := app.seedCluster(t, ctx, "Two reports", a, b)
	app.assignTopic(t, ctx, b, topic)
	app.assignTopic(t, ctx, c, topic)
	app.offlineExec(t, "UPDATE story_clusters SET overview_md='Harbor news' WHERE id=?", group)
	app.offlineExec(t, "UPDATE articles SET content_text='Longer report', content_html=? WHERE id=?", `<img width="1" src="ignore.png"><img src="../private.jpg?token=secret">`, a)
	app.offlineExec(t, "UPDATE articles SET extracted_html=? WHERE id=?", `<img src="other.png">`, b)
	app.offlineExec(t, "UPDATE articles SET source_meta=json_object('image_url',?) WHERE id=?", "https://api.example/private.jpg?token=secret", c)

	// The newspaper preserves citation order while the richer article supplies
	// the same picture as the web topic. Identical leads share a version.
	paper := func() model.PaperSection {
		t.Helper()
		var p model.OfflinePaper
		offlineJSON(t, app.request(t, "GET", "/api/offline/paper", "", nil), &p)
		if len(p.Sections) != 1 {
			t.Fatalf("paper sections: %v", p.Sections)
		}
		return p.Sections[0]
	}
	story := paper()
	if len(story.Sources) != 2 || story.Sources[0] != b || story.Image == nil || story.Image.ArticleID != a {
		t.Fatalf("expected the richer member's image and original source order: %+v", story)
	}
	version := story.Image.Version
	if len(version) != 32 || strings.Trim(version, "0123456789abcdef") != "" {
		t.Fatalf("invalid cache version %q", version)
	}
	var page model.OfflineTopic
	offlineJSON(t, app.request(t, "GET", fmt.Sprintf("/api/offline/topics/%d", topic), "", nil), &page)
	if len(page.Sections) != 2 {
		t.Fatalf("topic sections: %v", page.Sections)
	}
	for _, entry := range page.Sections {
		want := map[string]int64{"story": a, "article": c}[entry.Kind]
		if entry.Image == nil || entry.Image.ArticleID != want || entry.Image.Version != version {
			t.Fatalf("incorrect %s image: %+v", entry.Kind, entry.Image)
		}
	}
	app.offlineExec(t, "UPDATE articles SET content_html=NULL WHERE id=?", a)
	if fallback := paper().Image; fallback == nil || fallback.ArticleID != b || fallback.Version == version {
		t.Fatalf("wrong fallback image: %+v", fallback)
	}
	app.offlineExec(t, "UPDATE articles SET extracted_html=? WHERE id=?", `<img src="file:///invalid.jpg">`, b)
	if ref := paper().Image; ref != nil {
		t.Fatalf("unexpected image: %+v", ref)
	}
}

func TestOfflineImageTruncatedCluster(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid/rss", "Harbor")
	topic := app.seedTopic(t, ctx, "coast", "Coast")
	var members []int64
	for i := range 33 {
		id := app.seedArticle(t, ctx, f, fmt.Sprint(i), time.Now().Add(-time.Duration(i)*time.Hour), false)
		members = append(members, id)
	}
	app.assignTopic(t, ctx, members[0], topic)
	group := app.seedCluster(t, ctx, "Crowded", members...)
	app.offlineExec(t, "UPDATE story_clusters SET overview_md=? WHERE id=?", strings.Repeat("&", 11000), group)
	app.offlineExec(t, "UPDATE articles SET content_html=? WHERE id=?", `<img src="last.jpg">`, members[32])
	var page model.OfflineTopic
	offlineJSON(t, app.request(t, "GET", fmt.Sprintf("/api/offline/topics/%d", topic), "", nil), &page)
	if len(page.Sections) != 1 || len(page.Sections[0].Sources) != 32 || page.Sections[0].Image != nil {
		t.Fatal("image reference outlived a trimmed source")
	}
}

func TestOfflineImage(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "" || r.Referer() != "" || r.Header.Get("Cookie") != "" {
			t.Error("reader or publisher credentials leaked")
		}
		switch r.URL.Path {
		case "/photo":
			http.Redirect(w, r, "https://cdn.invalid/art", http.StatusFound)
		case "/art":
			// Alpha composites onto white. Odd rows have independent padding.
			img := image.NewNRGBA(image.Rect(0, 0, 11, 2))
			for _, x := range []int{0, 2, 8, 10} {
				img.Set(x, 0, color.Black)
			}
			img.Set(7, 1, color.Black)
			img.Set(9, 1, color.Black)
			if err := png.Encode(w, img); err != nil {
				t.Error(err)
			}
		case "/gray":
			img := image.NewGray(image.Rect(0, 0, 1152, 576))
			for i := range img.Pix {
				if i%2 == 0 {
					img.Pix[i] = 255
				}
			}
			if err := jpeg.Encode(w, img, nil); err != nil {
				t.Error(err)
			}
		case "/offset":
			frame := image.NewPaletted(image.Rect(1, 1, 3, 2), color.Palette{color.Black, color.White})
			if err := gif.EncodeAll(w, &gif.GIF{
				Image: []*image.Paletted{frame}, Delay: []int{0},
				Config: image.Config{ColorModel: frame.Palette, Width: 5, Height: 3},
			}); err != nil {
				t.Error(err)
			}
		case "/portrait":
			if err := png.Encode(w, image.NewGray(image.Rect(0, 0, 600, 1200))); err != nil {
				t.Error(err)
			}
		case "/huge":
			_ = png.Encode(w, image.NewGray(image.Rect(0, 0, 3000, 3000)))
		case "/overflow":
			_ = png.Encode(w, image.NewGray(image.Rect(0, 0, 128, 128)))
			_, _ = io.Copy(w, strings.NewReader(strings.Repeat("x", 5<<20)))
		case "/bad":
			_, _ = io.WriteString(w, "bad image")
		case "/private":
			http.Redirect(w, r, "http://127.0.0.1/art", http.StatusFound)
		default:
			t.Errorf("unrequested image %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	base, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := api.NewAuthManager("example", "", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	app := &apiTestApp{db: db.NewTestDB(t), client: &http.Client{}}
	stream := service.NewStreamService(app.db).WithOfflineImageTransport(savedAPIRewriteTransport{base: base})
	app.server = httptest.NewServer(api.NewRouter(api.RouterDeps{Stream: stream, Auth: auth.WithAPIToken("reader")}))
	defer app.server.Close()
	f := app.seedFeed(t, t.Context(), "https://unit.invalid/rss", "Harbor")
	a := app.seedArticle(t, t.Context(), f, "a", time.Now(), false)
	group := app.seedCluster(t, t.Context(), "A report", a)
	app.offlineExec(t, "UPDATE story_clusters SET overview_md='Harbor news' WHERE id=?", group)
	get := func(path string) *http.Response {
		t.Helper()
		req, err := http.NewRequest("GET", app.server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer reader")
		resp, err := app.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	lead := func(name string) string {
		t.Helper()
		app.offlineExec(t, "UPDATE articles SET content_html=? WHERE id=?", `<img src="https://news.invalid/`+name+`?token=secret">`, a)
		body := readAPIResponse(t, get("/api/offline/paper"))
		var paper model.OfflinePaper
		if err := json.Unmarshal(body, &paper); err != nil || len(paper.Sections) != 1 || paper.Sections[0].Image == nil || bytes.Contains(body, []byte("secret")) {
			t.Fatalf("invalid or unsafe paper: %v", err)
		}
		return paper.Sections[0].Image.Version
	}
	path := fmt.Sprintf("/api/offline/images/%d?version=", a)
	version := lead("photo")
	decodeAPIError(t, app.request(t, "GET", path+version, "", nil), 401)
	for _, invalid := range []string{"", "bad", strings.Repeat("A", 32)} {
		decodeAPIError(t, get(path+invalid), 400)
	}
	decodeAPIError(t, get(path+strings.Repeat("0", 32)), 409)
	decodeAPIError(t, get("/api/offline/images/0?version="+version), 400)
	decodeAPIError(t, get("/api/offline/images/123?version="+version), 404)
	if requests.Load() != 0 {
		t.Fatal("listing or invalid requests contacted a publisher")
	}
	var img model.OfflineImage
	offlineJSON(t, get(path+version+"&url=https://other.invalid/override"), &img)
	if img.Width != 11 || img.Height != 2 || img.Version != version || !bytes.Equal(img.Bits, []byte{0xa0, 0xa0, 0x01, 0x40}) {
		t.Fatalf("wrong size, bit order, padding or version: %+v", img)
	}
	grayVersion := lead("gray")
	decodeAPIError(t, get(path+version), 409)
	offlineJSON(t, get(path+grayVersion), &img)
	ink := 0
	for _, b := range img.Bits {
		ink += bits.OnesCount8(b)
	}
	if img.Width != 576 || img.Height != 288 || len(img.Bits) != 72*288 || ink < 75000 || ink > 91000 {
		t.Fatalf("expected half-tone landscape, got %dx%d and %d black pixels", img.Width, img.Height, ink)
	}
	offlineJSON(t, get(path+lead("offset")), &img)
	if img.Width != 5 || img.Height != 3 || !bytes.Equal(img.Bits, []byte{0, 0x60, 0}) {
		t.Fatal("offset frame must retain its position on a white canvas")
	}
	offlineJSON(t, get(path+lead("portrait")), &img)
	if img.Width != 144 || img.Height != 288 || len(img.Bits) != 18*288 {
		t.Fatalf("distorted portrait: %dx%d", img.Width, img.Height)
	}
	for _, name := range []string{"huge", "overflow", "bad", "private"} {
		resp := get(path + lead(name))
		body := readAPIResponse(t, resp)
		if resp.StatusCode != 404 || bytes.Contains(body, []byte("secret")) {
			t.Fatalf("%s: %d %q", name, resp.StatusCode, body)
		}
	}
	app.offlineExec(t, "UPDATE articles SET content_html=NULL WHERE id=?", a)
	decodeAPIError(t, get(path+version), 404)
	if app.articleReadState(t, t.Context(), a) {
		t.Fatal("loading a lead marked its article read")
	}
}

func TestOfflineImagePrivateFeed(t *testing.T) {
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("private image host received a request")
	}))
	defer private.Close()
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, private.URL+"/feed", "Local")
	a := app.seedArticle(t, ctx, f, "local", time.Now(), false)
	topic := app.seedTopic(t, ctx, "local", "Local")
	app.assignTopic(t, ctx, a, topic)
	app.offlineExec(t, "UPDATE articles SET content_html=? WHERE id=?", `<img src="`+private.URL+`/lead.png">`, a)
	var page model.OfflineTopic
	offlineJSON(t, app.request(t, "GET", fmt.Sprintf("/api/offline/topics/%d", topic), "", nil), &page)
	if len(page.Sections) != 1 || page.Sections[0].Image == nil {
		t.Fatal("missing local article lead")
	}
	path := fmt.Sprintf("/api/offline/images/%d?version=%s", a, page.Sections[0].Image.Version)
	decodeAPIError(t, app.request(t, "GET", path, "", nil), 404)
}

func TestOfflineImagePaperBudget(t *testing.T) {
	app := newAPITestApp(t, nil)
	ctx := t.Context()
	f := app.seedFeed(t, ctx, "https://unit.invalid/rss", "Harbor")
	a := app.seedArticle(t, ctx, f, "a", time.Now(), false)
	group := app.seedCluster(t, ctx, "News", a)
	app.offlineExec(t, "UPDATE story_clusters SET overview_md='A' WHERE id=?", group)
	paper := func() model.OfflinePaper {
		t.Helper()
		var p model.OfflinePaper
		offlineJSON(t, app.request(t, "GET", "/api/offline/paper", "", nil), &p)
		return p
	}
	encoded, err := json.Marshal(paper())
	if err != nil {
		t.Fatal(err)
	}
	// Leave a few bytes free. Adding an image reference would overflow.
	app.offlineExec(t, "UPDATE story_clusters SET overview_md=? WHERE id=?", strings.Repeat("x", service.OfflineMaxBytes-len(encoded)-4), group)
	if len(paper().Sections) != 1 {
		t.Fatal("expected the story to fit before adding its image")
	}
	app.offlineExec(t, "UPDATE articles SET content_html=? WHERE id=?", `<img src="news.png">`, a)
	sections := paper().Sections
	if len(sections) != 1 || sections[0].Image != nil || len(sections[0].Text) != service.OfflineMaxBytes-len(encoded)-4 {
		t.Fatal("an optional picture displaced a complete story")
	}
}
