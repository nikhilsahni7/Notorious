package services

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
)

const mobileSessionTTL = 10 * time.Minute

type MobilePage struct {
	SearchID string      `json:"search_id"`
	State    string      `json:"state"`
	Stage    int         `json:"stage"`
	Counts   [5]int      `json:"counts"`
	Partial  bool        `json:"partial"`
	Total    int         `json:"total"`
	Took     int         `json:"took_ms"`
	Results  []MobileRow `json:"results"`
}

type MobileRow struct {
	Document
	Level int `json:"relation_level"`
}

type MobileSessions struct {
	mu      sync.Mutex
	jobs    map[string]*MobileSession
	service *OpenSearchService
}

type MobileSession struct {
	mu                      sync.Mutex
	id, owner, region       string
	state                   string
	endReason               string
	stage                   int
	counts                  [5]int
	engineMS                int
	started, ended, touched time.Time
	spool                   *os.File
	offsets                 []int64
	done                    chan struct{}
	first                   chan struct{}
	once                    sync.Once
	resume                  chan struct{}
	cancel                  context.CancelFunc
}

func NewMobileSessions(service *OpenSearchService) *MobileSessions {
	return &MobileSessions{service: service, jobs: make(map[string]*MobileSession)}
}

func (m *MobileSessions) Begin(owner, region, number string) (*MobileSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var owned int
	var oldest *MobileSession
	var oldestTime time.Time
	var finished *MobileSession
	var finishedTime time.Time
	for _, j := range m.jobs {
		j.mu.Lock()
		if j.state == "complete" && (finished == nil || j.touched.Before(finishedTime)) {
			finished, finishedTime = j, j.touched
		}
		if j.owner == owner {
			owned++
			if j.state != "running" && (oldest == nil || j.touched.Before(oldestTime)) {
				oldest, oldestTime = j, j.touched
			}
		}
		j.mu.Unlock()
	}
	if owned >= 4 && oldest != nil {
		m.remove(oldest, "account_session_evicted")
		owned--
	}
	if len(m.jobs) >= 256 && finished != nil {
		m.remove(finished, "global_session_evicted")
	}
	if owned >= 4 {
		return nil, errors.New("linked search sessions busy: account limit")
	}
	if len(m.jobs) >= 256 {
		return nil, errors.New("linked search sessions busy: global limit")
	}
	file, err := os.CreateTemp("", "mobile-search-*")
	if err != nil {
		return nil, err
	}
	if err = os.Remove(file.Name()); err != nil {
		file.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	j := &MobileSession{id: uuid.NewString(), owner: owner, region: region, state: "running", started: now, touched: now, spool: file, offsets: []int64{0}, first: make(chan struct{}), done: make(chan struct{}), resume: make(chan struct{}, 1), cancel: cancel}
	m.jobs[j.id] = j
	go func() {
		timer := time.NewTimer(mobileSessionTTL)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				m.mu.Lock()
				j.mu.Lock()
				left := mobileSessionTTL - time.Since(j.touched)
				j.mu.Unlock()
				if left <= 0 {
					m.remove(j, "session_expired")
					m.mu.Unlock()
					return
				}
				m.mu.Unlock()
				timer.Reset(left)
			}
		}
	}()
	go j.run(ctx, m.service, number)
	return j, nil
}

func (m *MobileSessions) remove(j *MobileSession, reason string) {
	delete(m.jobs, j.id)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.state = "expired"
	j.endReason = reason
	j.cancel()
	log.Printf("Linked search %s ended reason=%s confirmed=%d stage=%d", j.id, reason, len(j.offsets)-1, j.stage)
	_ = j.spool.Close()
}

func (m *MobileSessions) Discard(j *MobileSession) {
	m.DiscardWithReason(j, "request_ended")
}

func (m *MobileSessions) DiscardWithReason(j *MobileSession, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[j.id] == j {
		m.remove(j, reason)
	}
}

func (m *MobileSessions) Lookup(id, owner, region string) *MobileSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil || j.owner != owner || j.region != region {
		return nil
	}
	return j
}

func (j *MobileSession) WaitFirst(ctx context.Context) error {
	select {
	case <-j.first:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (j *MobileSession) Continue() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state == "paused" {
		j.state = "running"
		j.touched = time.Now()
		j.resume <- struct{}{}
	}
}

func (j *MobileSession) Page(from, size int) (MobilePage, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state == "expired" {
		return MobilePage{}, errors.New("session expired")
	}
	j.touched = time.Now()
	total := len(j.offsets) - 1
	end := j.ended
	if j.state == "running" {
		end = time.Now()
	}
	page := MobilePage{SearchID: j.id, State: j.state, Stage: j.stage, Counts: j.counts, Total: total, Partial: j.state != "complete", Took: int(end.Sub(j.started).Milliseconds()), Results: []MobileRow{}}
	from = min(max(from, 0), total)
	to := from + min(max(0, min(size, 100)), total-from)
	reader := json.NewDecoder(io.NewSectionReader(j.spool, j.offsets[from], j.offsets[to]-j.offsets[from]))
	for i := from; i < to; i++ {
		var row MobileRow
		if err := reader.Decode(&row); err != nil {
			return MobilePage{}, err
		}
		page.Results = append(page.Results, row)
	}
	return page, nil
}

func (j *MobileSession) run(ctx context.Context, service *OpenSearchService, number string) {
	seen := make(map[mobileHitKey]bool)
	work, stop := context.WithTimeout(ctx, mobileSearchBudget)
	defer close(j.done)
	defer func() { stop(); j.once.Do(func() { close(j.first) }) }()
	scan := func(rank int, clauses []mobileClause, _ []string, collect func(Document)) error {
		level := max(0, rank)
		j.mu.Lock()
		j.stage = level
		j.mu.Unlock()
		for attempt := 0; ; attempt++ {
			var storageError error
			started := time.Now()
			j.mu.Lock()
			before := len(j.offsets) - 1
			j.mu.Unlock()
			took, err := service.scanMobileBatch(work, j.region, clauses, true, func(hit opensearchapi.SearchHit) error {
				key := mobileHitKey{hit.Index, hit.ID}
				if key.index == "" || key.id == "" {
					return errors.New("missing record identity")
				}
				if seen[key] {
					return nil
				}
				row := MobileRow{Level: level}
				if err := json.Unmarshal(hit.Source, &row.Document); err != nil {
					return err
				}
				encoded, err := json.Marshal(row)
				if err != nil {
					return err
				}
				j.mu.Lock()
				defer j.mu.Unlock()
				if ctx.Err() != nil {
					return ctx.Err()
				}
				offset := j.offsets[len(j.offsets)-1]
				n, err := j.spool.WriteAt(encoded, offset)
				if err != nil {
					storageError = err
					return err
				}
				j.offsets = append(j.offsets, offset+int64(n))
				j.counts[level]++
				seen[key] = true
				if collect != nil {
					collect(row.Document)
				}
				j.once.Do(func() { close(j.first) })
				return nil
			})
			j.mu.Lock()
			j.engineMS += took
			j.mu.Unlock()
			elapsed := time.Since(started)
			if elapsed >= time.Second || err != nil {
				reason := "none"
				switch {
				case ctx.Err() != nil:
					reason = "session_canceled"
				case work.Err() != nil:
					reason = "budget_exhausted"
				case storageError != nil:
					reason = "spool_error"
				case err != nil && strings.Contains(err.Error(), "time_exceeded_exception"):
					reason = "opensearch_timeout"
				case err != nil && strings.Contains(err.Error(), "incomplete OpenSearch mobile search batch"):
					reason = "incomplete_batch"
				case err != nil:
					reason = "query_error"
				}
				j.mu.Lock()
				added := len(j.offsets) - 1 - before
				j.mu.Unlock()
				log.Printf("Linked search %s batch stage=%d attempt=%d clauses=%d added=%d engine_ms=%d wall_ms=%d result=%s", j.id, level, attempt+1, len(clauses), added, took, elapsed.Milliseconds(), reason)
			}
			if err == nil || ctx.Err() != nil || storageError != nil || rank < 0 {
				return err
			}
			if attempt == 0 && work.Err() == nil {
				continue
			}
			stop()
			j.mu.Lock()
			if ctx.Err() != nil {
				j.mu.Unlock()
				return ctx.Err()
			}
			j.state = "paused"
			j.ended = time.Now()
			j.once.Do(func() { close(j.first) })
			j.mu.Unlock()
			log.Printf("Linked search %s paused at stage %d", j.id, level)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-j.resume:
			}
			work, stop = context.WithTimeout(ctx, mobileSearchBudget)
			attempt = -1
		}
	}
	err := discoverMobile(number, true, scan)
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	j.ended = time.Now()
	if err != nil {
		j.state = "failed"
		return
	}
	j.state = "complete"
	log.Printf("Linked search %s completed with %d records in %dms", j.id, len(j.offsets)-1, j.ended.Sub(j.started).Milliseconds())
}

func (j *MobileSession) FinalTotal() int {
	<-j.done
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.offsets) - 1
}

// MetricsFinal waits for traversal to finish or the session to be discarded.
func (j *MobileSession) MetricsFinal() (string, int, int64, int, string) {
	<-j.done
	j.mu.Lock()
	defer j.mu.Unlock()
	state := j.state
	if state != "complete" {
		state = "canceled"
	}
	end := j.ended
	if end.IsZero() || state == "canceled" {
		end = time.Now()
	}
	return state, len(j.offsets) - 1, end.Sub(j.started).Milliseconds(), j.engineMS, j.endReason
}
