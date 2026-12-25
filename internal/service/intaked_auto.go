package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/obra/edition/internal/db"
)

const (
	intakedAutoSendKey = "intaked_auto_send"
	// A story's document changes at most this often without the reader asking.
	intakedAutoInterval = 6 * time.Hour
	intakedAutoRetry    = time.Hour
)

// AutoSend reports whether tracked stories go to intaked without asking.
func (s *IntakedSender) AutoSend(ctx context.Context) (bool, error) {
	var on bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_settings WHERE key = ? AND value = 'true')`, intakedAutoSendKey).Scan(&on)
	return on, err
}

func (s *IntakedSender) SetAutoSend(ctx context.Context, on bool) error {
	_, err := s.db.Exec(ctx, `INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		intakedAutoSendKey, fmt.Sprint(on), db.Now())
	return err
}

// RunAutoSend sends tracked stories every interval until ctx ends.
func (s *IntakedSender) RunAutoSend(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := s.SendTracked(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("automatic send to intaked will try again", "error", err)
		}
	}
}

// intakedDueSQL finds tracked stories that may be sent now. It holds every rule
// that keeps a story back, except whether its material changed.
const intakedDueSQL = `SELECT t.kind, t.target_id, COALESCE(d.source_id, ''), COALESCE(d.evidence_hash, ''),
		MAX(COALESCE(d.copy_id, 0), COALESCE((SELECT MAX(c.id) FROM story_copies c WHERE c.kind = t.kind AND c.target_id = t.target_id), 0))
	FROM tracked_stories t
	LEFT JOIN story_intaked_documents d ON d.kind = t.kind AND d.target_id = t.target_id
	LEFT JOIN story_intaked_auto_sends a ON a.kind = t.kind AND a.target_id = t.target_id
	WHERE EXISTS (SELECT 1 FROM app_settings WHERE key = '` + intakedAutoSendKey + `' AND value = 'true')
		AND a.removed_at IS NULL AND COALESCE(a.retry_at, '') <= ? AND COALESCE(d.updated_at, '') <= ?`

type intakedDue struct {
	kind         string
	id           int64
	sourceID     string
	evidenceHash string
	// newestCopyID is the newest saved copy. The story as it is now covers it.
	newestCopyID int64
}

func (s *IntakedSender) due(ctx context.Context, filter string, args ...any) ([]intakedDue, error) {
	now := time.Now().UTC()
	args = append([]any{db.FormatTime(now), db.FormatTime(now.Add(-intakedAutoInterval))}, args...)
	return queryAll(ctx, s.db, intakedDueSQL+filter, func(row rowScanner) (intakedDue, error) {
		var d intakedDue
		err := row.Scan(&d.kind, &d.id, &d.sourceID, &d.evidenceHash, &d.newestCopyID)
		return d, err
	}, args...)
}

// SendTracked makes one pass over the tracked stories. A story that fails waits
// for intakedAutoRetry and ends the pass, so an outage holds up one story
// per pass and the next pass starts with the others. Errors never name a
// story.
func (s *IntakedSender) SendTracked(ctx context.Context) error {
	stories, err := s.due(ctx, ` ORDER BY t.created_at, t.kind, t.target_id`)
	if err != nil {
		return fmt.Errorf("list tracked stories: %w", err)
	}
	for _, story := range stories {
		err := s.sendTracked(ctx, story.kind, story.id)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			continue
		}
		_, saveErr := s.db.Exec(ctx, `INSERT INTO story_intaked_auto_sends (kind, target_id, retry_at) VALUES (?, ?, ?)
			ON CONFLICT (kind, target_id) DO UPDATE SET retry_at = excluded.retry_at`,
			story.kind, story.id, db.FormatTime(time.Now().UTC().Add(intakedAutoRetry)))
		return errors.Join(err, saveErr)
	}
	return nil
}

// sendTracked sends the story as it is now, without saving a copy.
func (s *IntakedSender) sendTracked(ctx context.Context, kind string, id int64) error {
	lock := s.storyLock(kind, id)
	lock.Lock()
	defer lock.Unlock()
	// The reader may have untracked, removed or sent it since the pass began.
	stories, err := s.due(ctx, ` AND t.kind = ? AND t.target_id = ?`, kind, id)
	if err != nil || len(stories) == 0 {
		return err
	}
	story := stories[0]
	draft, err := s.copies.collect(ctx, kind, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	hash, err := storyCopyEvidenceHash(draft)
	if err != nil || hash == story.evidenceHash {
		return err
	}
	draft.ID, draft.CreatedAt = story.newestCopyID, time.Now().UTC()
	// A Karakeep list feed is named after the reader's own list.
	for i, source := range draft.Sources {
		if source.fromKarakeep {
			draft.Sources[i].Publisher = ""
			if page, err := url.Parse(source.URL); err == nil {
				draft.Sources[i].Publisher = page.Hostname()
			}
		}
	}
	if story.sourceID == "" {
		story.sourceID = newIntakedSourceID(kind, id)
	}

	deliverCtx, cancel := context.WithTimeout(ctx, intakedTimeout)
	defer cancel()
	envelope := newIntakedEnvelope(draft, story.sourceID)
	documentID, problem := s.deliver(deliverCtx, envelope)
	if problem != "" {
		return errors.New(problem)
	}
	recordCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	return s.record(recordCtx, draft, story.sourceID, documentID, "", hash, envelope.partlySearchable(), "", "")
}

// stopAutoSend remembers that the reader removed this story from intaked.
func (s *IntakedSender) stopAutoSend(ctx context.Context, kind string, id int64) error {
	_, err := s.db.Exec(ctx, `INSERT INTO story_intaked_auto_sends (kind, target_id, removed_at) VALUES (?, ?, ?)
		ON CONFLICT (kind, target_id) DO UPDATE SET removed_at = excluded.removed_at`, kind, id, db.Now())
	return err
}

// storyLock keeps an automatic send and a removal of the same story apart from
// each other and from the reader's own sends, which only share it.
func (s *IntakedSender) storyLock(kind string, id int64) *sync.RWMutex {
	lock, _ := s.locks.LoadOrStore(fmt.Sprintf("%s:%d", kind, id), &sync.RWMutex{})
	return lock.(*sync.RWMutex)
}
