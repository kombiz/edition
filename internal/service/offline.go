package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

const (
	OfflineMaxBytes       = 64 * 1024
	OfflineTopicsMaxBytes = 4 * OfflineMaxBytes
	offlineBatch          = 16
	offlineChunk          = 10 * 1024 // Even a six-byte JSON escape per byte fits.
)

func offlineLibrary(ctx context.Context, q db.Querier) (model.OfflineLibrary, int64, error) {
	var library model.OfflineLibrary
	var latest int64
	err := q.QueryRow(ctx, `SELECT library_id,generation,
        COALESCE((SELECT seq FROM sqlite_sequence WHERE name='offline_items'),0)
        FROM offline_library WHERE id=1`).Scan(&library.LibraryID, &library.Generation, &latest)
	return library, latest, err
}

func contentVersion(library model.OfflineLibrary, id, revision int64) string {
	return fmt.Sprintf("%s-%s-%d-%d", library.LibraryID, library.Generation, id, revision)
}

const offlineBody = `CAST(COALESCE(NULLIF(a.extracted_text,''),a.content_text,'') AS BLOB)`

// Restrict user-provided labels in SQLite. Two 192-character fields per row
// leave room for 16 results even with six-byte JSON escapes throughout.
const offlineSelect = `
SELECT i.seq, f.id, f.unsubscribed_at IS NULL AND f.kind != 'manual',
       COALESCE(i.article_id,0), substr(CASE WHEN a.id IS NULL THEN f.title ELSE a.title END,1,192),
       f.kind, COALESCE(substr(c.name,1,192),''),
       CASE WHEN i.feed_id IS NULL THEN 0 ELSE
           (SELECT count(*) FROM articles x WHERE x.feed_id=f.id AND x.is_read=0) END,
       COALESCE(substr(a.published_at,1,32),''), COALESCE(a.is_read,0), COALESCE(a.read_revision,0),
       COALESCE(a.is_saved,0), COALESCE(substr(a.saved_at,1,32),''), COALESCE(a.content_revision,0),
       length(` + offlineBody + `), COALESCE(sc.id,0), COALESCE(substr(sc.headline,1,192),'')
FROM offline_items i
LEFT JOIN articles a ON a.id=i.article_id
JOIN feeds f ON f.id=COALESCE(i.feed_id,a.feed_id)
LEFT JOIN categories c ON c.id=f.category_id
LEFT JOIN story_cluster_articles m ON m.article_id=i.article_id
LEFT JOIN story_clusters sc ON sc.id=m.cluster_id
`

func scanOffline(row rowScanner, library model.OfflineLibrary) (int64, model.OfflineItem, error) {
	var seq, id, revision int64
	var feed model.OfflineFeed
	var article model.OfflineArticle
	err := row.Scan(&seq, &article.FeedID, &article.Subscribed, &id, &article.Title,
		&feed.FeedKind, &feed.Category, &feed.UnreadCount,
		&article.PublishedAt, &article.IsRead, &article.ReadRevision, &article.IsSaved, &article.SavedAt,
		&revision, &article.BodyBytes, &article.ClusterID, &article.Headline)
	if err != nil {
		return 0, model.OfflineItem{}, err
	}
	if id == 0 {
		feed.Title, feed.Subscribed = article.Title, article.Subscribed
		return seq, model.OfflineItem{Kind: "feed", ID: article.FeedID, Feed: &feed}, nil
	}
	article.ContentVersion = contentVersion(library, id, revision)
	return seq, model.OfflineItem{Kind: "article", ID: id, Article: &article}, nil
}

// Each pass has a fixed upper bound. An updated row moves above it and will
// reappear in the next pass. A terminal cursor resumes with a fresh bound.
func (s *StreamService) OfflineSync(ctx context.Context, cursor string) (*model.OfflinePage, error) {
	library, latest, err := offlineLibrary(ctx, s.db)
	if err != nil {
		return nil, err
	}
	prefix := library.LibraryID + "-" + library.Generation + "-"
	after, through := int64(0), latest
	if cursor != "" {
		tail, ok := strings.CutPrefix(cursor, prefix)
		if !ok {
			return nil, ErrConflict
		}
		first, last, more := strings.Cut(tail, "-")
		after, err = strconv.ParseInt(first, 10, 64)
		if err != nil || after < 0 {
			return nil, ErrInvalidInput
		}
		if more {
			through, err = strconv.ParseInt(last, 10, 64)
			if err != nil || through <= after {
				return nil, ErrInvalidInput
			}
		}
		if through > latest || after > latest {
			return nil, ErrConflict
		}
	}
	rows, err := s.db.Query(ctx, offlineSelect+`WHERE i.seq>? AND i.seq<=? ORDER BY i.seq LIMIT 129`, after, through)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := &model.OfflinePage{OfflineLibrary: library, Changes: []model.OfflineItem{}}
	left := OfflineMaxBytes - 512 // library, generation, cursors, punctuation and trailing newline
	for rows.Next() {
		seq, item, err := scanOffline(rows, library)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		if len(page.Changes) == 128 || len(data)+1 > left {
			page.HasMore = true
			break
		}
		left -= len(data) + 1
		page.Changes = append(page.Changes, item)
		after = seq
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if page.HasMore {
		page.NextCursor = fmt.Sprintf("%s%d-%d", prefix, after, through)
	} else {
		page.NextCursor = prefix + strconv.FormatInt(through, 10)
	}
	return page, nil
}

func (s *StreamService) OfflineText(ctx context.Context, id int64, version string, offset int64) (*model.OfflineText, error) {
	if offset < 0 || offset > 1<<31 || version == "" {
		return nil, ErrInvalidInput
	}
	text := &model.OfflineText{ArticleID: id}
	var revision, size int64
	var chunk []byte
	err := s.db.QueryRow(ctx, `SELECT library_id,generation,a.content_revision,
           length(`+offlineBody+`),substr(`+offlineBody+`,?,?)
           FROM articles a CROSS JOIN offline_library WHERE a.id=?`, offset+1, offlineChunk, id).
		Scan(&text.LibraryID, &text.Generation, &revision, &size, &chunk)
	if errors.Is(err, db.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	text.ContentVersion = contentVersion(text.OfflineLibrary, id, revision)
	if text.ContentVersion != version {
		return nil, ErrConflict
	}
	if offset > size || (len(chunk) > 0 && !utf8.RuneStart(chunk[0])) {
		return nil, ErrInvalidInput
	}
	// Trim an incomplete final rune without advancing past its leading byte.
	for cut := 0; cut < utf8.UTFMax-1 && len(chunk) > 0 && !utf8.Valid(chunk); cut++ {
		chunk = chunk[:len(chunk)-1]
	}
	if !utf8.Valid(chunk) || (len(chunk) == 0 && offset < size) {
		return nil, ErrInvalidInput
	}
	text.Text = string(chunk)
	text.NextOffset = offset + int64(len(chunk))
	text.HasMore = text.NextOffset < size
	return text, nil
}

func checkOfflineBatch(ctx context.Context, q db.Querier, library model.OfflineLibrary, ids []int64) error {
	if len(ids) == 0 || len(ids) > offlineBatch || library.LibraryID == "" || library.Generation == "" {
		return ErrInvalidInput
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id < 1 || seen[id] {
			return ErrInvalidInput
		}
		seen[id] = true
	}
	current, _, err := offlineLibrary(ctx, q)
	if err != nil {
		return err
	}
	if current != library {
		return ErrConflict
	}
	return nil
}

func offlineArticle(ctx context.Context, q db.Querier, library model.OfflineLibrary, id int64) (model.OfflineItem, error) {
	_, item, err := scanOffline(q.QueryRow(ctx, offlineSelect+`WHERE i.article_id=?`, id), library)
	if errors.Is(err, db.ErrNoRows) {
		return model.OfflineItem{ID: id, Kind: "article", Status: "missing"}, nil
	}
	item.Status = "present"
	return item, err
}

func (s *StreamService) OfflineRevalidate(ctx context.Context, library model.OfflineLibrary, ids []int64, versions []string) (*model.OfflineResults, error) {
	if versions != nil && len(versions) != len(ids) {
		return nil, ErrInvalidInput
	}
	if err := checkOfflineBatch(ctx, s.db, library, ids); err != nil {
		return nil, err
	}
	out := &model.OfflineResults{OfflineLibrary: library}
	for _, id := range ids {
		item, err := offlineArticle(ctx, s.db, library, id)
		if err != nil {
			return nil, err
		}
		out.Results = append(out.Results, item)
	}
	if versions != nil {
		// Reserve space for every result before packing text. JSON escaping
		// can make a short source larger than the remaining response budget.
		metadata, err := json.Marshal(out)
		if err != nil {
			return nil, err
		}
		left := OfflineMaxBytes - len(metadata) - 1
		for i, item := range out.Results {
			a := item.Article
			if a == nil || versions[i] == a.ContentVersion || (!a.Subscribed && !a.IsSaved) ||
				a.BodyBytes > offlineChunk || a.BodyBytes > int64(left) {
				continue
			}
			part, err := s.OfflineText(ctx, item.ID, a.ContentVersion, 0)
			if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if part.HasMore || int64(len(part.Text)) != a.BodyBytes {
				continue
			}
			encoded, err := json.Marshal(part.Text)
			if err != nil {
				return nil, err
			}
			size := len(encoded) + len(`,"text":`)
			if size <= left {
				a.Text = &part.Text
				left -= size
			}
		}
	}
	return out, nil
}

// OfflineRead checks the observed revision at the write itself. Replaying a
// batch after a lost reply leaves the first read time and later unreads intact.
func (s *MutationService) OfflineRead(ctx context.Context, library model.OfflineLibrary, reads []model.OfflineRead) (*model.OfflineResults, error) {
	ids := make([]int64, len(reads))
	for i, read := range reads {
		if read.ReadRevision == nil || *read.ReadRevision < 0 {
			return nil, ErrInvalidInput
		}
		ids[i] = read.ArticleID
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := checkOfflineBatch(ctx, tx, library, ids); err != nil {
		return nil, err
	}
	out := &model.OfflineResults{OfflineLibrary: library}
	now := db.Now()
	for _, read := range reads {
		result, err := tx.Exec(ctx, `UPDATE articles SET is_read=1,read_story=1,read_at=?,state_updated_at=?
               WHERE id=? AND read_revision=? AND is_read=0`, now, now, read.ArticleID, *read.ReadRevision)
		if err != nil {
			return nil, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		// SQLite RETURNING precedes AFTER triggers. Read the final revision
		// in this transaction before letting any other writer proceed.
		item, err := offlineArticle(ctx, tx, library, read.ArticleID)
		if err != nil {
			return nil, err
		}
		if item.Article != nil {
			switch {
			case count != 0:
				item.Status = "applied"
			case item.Article.IsRead:
				item.Status = "already_read"
			default:
				item.Status = "conflict"
			}
		}
		out.Results = append(out.Results, item)
	}
	return out, tx.Commit()
}

// OfflinePaper includes the same ordered briefs and live topic state as the
// dated edition. Ranked topic pages travel separately from the written paper.
func (s *StreamService) OfflinePaper(ctx context.Context) (*model.OfflinePaper, error) {
	library, _, err := offlineLibrary(ctx, s.db)
	if err != nil {
		return nil, err
	}
	out := &model.OfflinePaper{OfflineLibrary: library, Sections: []model.PaperSection{}}
	var id int64
	lead := model.PaperSection{Kind: "lead"}
	err = s.db.QueryRow(ctx, `SELECT id,substr(period_end,1,10),title,summary_md,source_article_count
      FROM editions WHERE cadence='edition' ORDER BY period_end DESC,id DESC LIMIT 1`).
		Scan(&id, &out.Date, &lead.Title, &lead.Text, &lead.Count)
	if err != nil && !errors.Is(err, db.ErrNoRows) {
		return nil, err
	}
	if id != 0 {
		out.Sections = append(out.Sections, lead)
	}
	meta, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	left := OfflineMaxBytes - len(meta) - 1
	// Reserve space for story overviews even with many custom topics.
	var edition model.Edition
	edition.ID = id
	if err := NewEditionService(s.db, nil, false).loadEditionBriefs(ctx, &edition); err != nil {
		return nil, err
	}
	for _, b := range edition.TopicBriefs {
		brief := model.PaperSection{Kind: "topic", Title: b.TopicName, Text: b.SummaryMD, Count: b.StoryCount, Sources: b.CitedArticleIDs, Unread: b.UnreadCount, Dimmed: b.IsDimmed}
		if b.TopicID != nil {
			brief.TopicID = *b.TopicID
		}
		encoded, err := json.Marshal(brief)
		if err != nil {
			return nil, err
		}
		if len(encoded)+1 > left-16*1024 {
			continue
		}
		left -= len(encoded) + 1
		out.Sections = append(out.Sections, brief)
	}
	// Assign a cluster once, using its members' published topics. Give each
	// section a turn before a busy topic can exhaust the response budget.
	start := len(out.Sections)
	rows, err := s.db.Query(ctx, `WITH recent AS (
		SELECT id,headline,overview_md,article_count,last_published_at
		FROM story_clusters WHERE length(overview_md)>0
		ORDER BY last_published_at DESC,id DESC LIMIT 32
	), stories AS (
		SELECT c.*, COALESCE((
			SELECT b.topic_name FROM story_cluster_articles m
			JOIN article_topics t ON t.article_id=m.article_id
			JOIN edition_topic_briefs b ON b.topic_id=t.topic_id AND b.edition_id=?
			WHERE m.cluster_id=c.id GROUP BY b.id
			ORDER BY COUNT(*) DESC,SUM(t.confidence) DESC,b.sort_order,b.id LIMIT 1
		),'') AS topic FROM recent c
	)
	SELECT headline,overview_md,article_count,topic,
		(SELECT json_group_array(json_object('id',id,'outlet',outlet,'title',title,
			'url',url,'published',published_at,'richness',richness)) FROM (
			SELECT a.id,`+feedTitleColumn+` AS outlet,a.title,a.url,a.published_at,`+clusterRichnessSQL+` AS richness
			FROM story_cluster_articles m
			JOIN articles a ON a.id=m.article_id JOIN feeds f ON f.id=a.feed_id
			WHERE m.cluster_id=s.id ORDER BY a.id DESC LIMIT 32
		))
	FROM stories s
	ORDER BY row_number() OVER (PARTITION BY topic ORDER BY last_published_at DESC,id DESC),
		last_published_at DESC,id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []model.PaperSection
	var clusters []model.StreamItem
	for rows.Next() {
		section := model.PaperSection{Kind: "story"}
		var members string
		if err := rows.Scan(&section.Title, &section.Text, &section.Count, &section.Topic, &members); err != nil {
			return nil, err
		}
		cluster, err := paperCredits(&section, members)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, section)
		clusters = append(clusters, cluster)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.hydrateLeadImages(ctx, clusters); err != nil {
		return nil, err
	}
	for i, section := range candidates {
		encoded, err := json.Marshal(section)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(section.Text) == "" || len(encoded)+1 > left {
			continue
		}
		left -= len(encoded) + 1
		section.Image = offlineLeadImage(clusters[i])
		out.Sections = append(out.Sections, section)
	}
	limitPictures(out.Sections[start:], left)
	order := map[string]int{}
	for i, section := range out.Sections[:start] {
		if section.Kind == "topic" {
			order[section.Title] = i
		}
	}
	stories := out.Sections[start:]
	sort.SliceStable(stories, func(i, j int) bool {
		a, b := stories[i].Topic, stories[j].Topic
		if a == "" || b == "" {
			return b == "" && a != ""
		}
		if order[a] != order[b] {
			return order[a] < order[b]
		}
		return a < b
	})
	return out, nil
}

// Only link a citation to a reader article if the URL identifies an actual
// member of this story. The remaining links retain their published wording.
func paperCredits(section *model.PaperSection, members string) (model.StreamItem, error) {
	var articles []struct {
		model.PaperCredit
		ID        int64
		URL       string
		Published string
		Richness  int
	}
	if err := json.Unmarshal([]byte(members), &articles); err != nil {
		return model.StreamItem{}, err
	}
	// Keep citations in paper order. Pick the image from the same sources
	// in web order so a story keeps its picture across views.
	ranked := make([]clusterMember, len(articles))
	for i, a := range articles {
		addPaperCredit(section, a.ID, a.URL, a.PaperCredit)
		published, err := db.ParseTime(a.Published)
		if err != nil {
			return model.StreamItem{}, err
		}
		ranked[i] = clusterMember{article: model.Article{ID: a.ID, PublishedAt: published}, richness: a.Richness}
	}
	return buildClusterStreamItem(clusterRow{}, ranked), nil
}

func addPaperCredit(section *model.PaperSection, id int64, url string, credit model.PaperCredit) {
	section.Sources = append(section.Sources, id)
	section.Credits = append(section.Credits, credit)
	if url != "" {
		section.Text = strings.ReplaceAll(section.Text, "]("+url+")", "](article:"+strconv.FormatInt(id, 10)+")")
	}
}

// A read can remove items before the next page. Anchor the boundary to
// the first unseen item, with a numeric position for an expired anchor or
// a page already on the reader that only recorded an offset.
type topicPosition struct {
	kind  string
	id    int64
	start int
}

func topicCursor(offset int, item model.StreamItem) string {
	return encodeStreamCursor(offset) + "_" + item.Kind + "_" + strconv.FormatInt(item.ID, 10)
}

func (p *topicPosition) locate(entries []streamEntry, offset int) int {
	p.start = offset
	if p.id != 0 {
		for i := range entries {
			item := &entries[i].item
			if item.ID == p.id && item.Kind == p.kind {
				p.start = i
				break
			}
		}
	}
	return p.start
}

// OfflineTopics returns a nonempty prefix. A matching version omits only
// the page body, leaving an explicit result for every position we consumed.
func (s *StreamService) OfflineTopics(ctx context.Context, library model.OfflineLibrary, ids []int64, versions []string, maxBytes int) (*model.OfflineTopics, error) {
	if maxBytes < OfflineMaxBytes || maxBytes > OfflineTopicsMaxBytes {
		return nil, ErrInvalidInput
	}
	if versions != nil && len(versions) != len(ids) {
		return nil, ErrInvalidInput
	}
	if err := checkOfflineBatch(ctx, s.db, library, ids); err != nil {
		return nil, err
	}
	out := &model.OfflineTopics{OfflineLibrary: library, Results: []model.OfflineTopicResult{}}
	header, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	left := maxBytes - len(header) - 1
	for i, id := range ids {
		// Keep a stable first page independent of its position in the batch.
		// Reserve space for the library, result envelope and version.
		page, err := s.offlineTopic(ctx, id, "", OfflineMaxBytes-512)
		if err != nil {
			return nil, err
		}
		if page.OfflineLibrary != library {
			return nil, ErrConflict
		}
		content, err := json.Marshal(page)
		if err != nil {
			return nil, err
		}
		r := model.OfflineTopicResult{TopicID: id, Version: fmt.Sprintf("%x", sha256.Sum256(content))}
		if versions == nil || versions[i] != r.Version {
			r.Page = page
		}
		encoded, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		size := len(encoded)
		if i > 0 {
			size++
		}
		if size > left {
			if i == 0 {
				return nil, errors.New("offline section exceeds reply budget")
			}
			break
		}
		left -= size
		out.Results = append(out.Results, r)
	}
	return out, nil
}

// OfflineTopic keeps the web candidate window, ranking and source order.
// A wire page can end early, so resume after the last item actually sent.
func (s *StreamService) OfflineTopic(ctx context.Context, id int64, cursor string) (*model.OfflineTopic, error) {
	return s.offlineTopic(ctx, id, cursor, OfflineMaxBytes)
}

func (s *StreamService) offlineTopic(ctx context.Context, id int64, cursor string, budget int) (*model.OfflineTopic, error) {
	offset, anchor, ok := strings.Cut(cursor, "_")
	var position topicPosition
	if ok {
		kind, raw, found := strings.Cut(anchor, "_")
		key, err := strconv.ParseInt(raw, 10, 64)
		if !found || offset == "" || (kind != "article" && kind != "cluster") || err != nil || key <= 0 {
			return nil, ErrInvalidInput
		}
		position.kind, position.id = kind, key
	}
	page, err := s.getStream(ctx, model.StreamQuery{Scope: "topic", ScopeID: id, Filter: "unread", Sort: "ranked", Cursor: offset}, &position)
	if err != nil {
		return nil, err
	}
	library, _, err := offlineLibrary(ctx, s.db)
	if err != nil {
		return nil, err
	}
	out := &model.OfflineTopic{OfflineLibrary: library, TopicID: id, Sections: []model.PaperSection{}, NextCursor: page.NextCursor}
	header, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	left := budget - len(header) - 64 // newline and room for a continuation
	for _, item := range page.Items {
		entry := model.PaperSection{Kind: "article", Title: item.Headline, Text: item.Snippet, Count: 1}
		if item.Kind == "cluster" {
			entry.Kind = "story"
			entry.Count = len(item.Articles)
			if err := s.db.QueryRow(ctx, "SELECT coalesce(overview_md,'') FROM story_clusters WHERE id=?", item.ID).Scan(&entry.Text); err != nil {
				return nil, err
			}
			for _, source := range item.Articles {
				addPaperCredit(&entry, source.ID, source.URL, model.PaperCredit{Outlet: source.FeedTitle, Title: source.Title})
			}
		} else {
			addPaperCredit(&entry, item.ID, "", model.PaperCredit{Outlet: item.FeedTitle, Title: item.Headline})
		}
		encoded, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		if len(encoded)+1 > left && len(out.Sections) > 0 {
			out.NextCursor = topicCursor(position.start+len(out.Sections), item)
			break
		}
		// An unusually large cluster still needs a way into its sources.
		if len(encoded)+1 > left {
			entry.Text = coverageTruncate(entry.Text, 4096)
			entry.Title = coverageTruncate(entry.Title, 256)
			n := min(len(entry.Sources), 32)
			entry.Sources, entry.Credits = entry.Sources[:n], entry.Credits[:n]
			if item.Kind == "cluster" {
				item.Articles = item.Articles[:n]
			}
			for i := range entry.Credits {
				entry.Credits[i].Title = coverageTruncate(entry.Credits[i].Title, 120)
				entry.Credits[i].Outlet = coverageTruncate(entry.Credits[i].Outlet, 48)
			}
			encoded, err = json.Marshal(entry)
			if err != nil {
				return nil, err
			}
		}
		left -= len(encoded) + 1
		entry.Image = offlineLeadImage(item)
		out.Sections = append(out.Sections, entry)
	}
	limitPictures(out.Sections, left)
	return out, nil
}

// Allocate room for text and citations first. An optional picture should
// never displace the next story or force a shorter overview.
func limitPictures(sections []model.PaperSection, left int) {
	for i, section := range sections {
		if section.Image == nil {
			continue
		}
		ref, err := json.Marshal(section.Image)
		size := len(ref) + len(`,"image":`)
		if err != nil || size > left {
			sections[i].Image = nil
			continue
		}
		left -= size
	}
}
