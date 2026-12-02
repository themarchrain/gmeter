package history

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const profileVersion = 1

// Default history retention limits.
const (
	DefaultDebugLimit         = 200
	DefaultLoadLimit          = 100
	DefaultBodyBudget   int64 = 32 << 20
)

// Kind identifies the two local history kinds.
type Kind string

const (
	KindDebug Kind = "debug"
	KindLoad  Kind = "load"
)

// BodyState reports whether a record's message bodies are available.
type BodyState string

const (
	BodiesAvailable   BodyState = "available"
	BodiesNotRetained BodyState = "not_retained"
	BodiesCleared     BodyState = "cleared"
	BodiesNone        BodyState = "none"
)

// ClearScope selects what to clear for a workspace.
type ClearScope string

const (
	ClearBodies ClearScope = "bodies"
	ClearAll    ClearScope = "all"
)

// ErrNotFound reports a missing history record.
var ErrNotFound = errors.New("history record not found")

// Summary is the persisted metadata and statistics of one record.
type Summary struct {
	ID                      string           `json:"id"`
	WorkspaceID             string           `json:"workspaceId"`
	Kind                    Kind             `json:"kind"`
	CreatedAt               time.Time        `json:"createdAt"`
	Target                  string           `json:"target,omitempty"`
	Targets                 []string         `json:"targets,omitempty"`
	RequestID               string           `json:"requestId,omitempty"`
	Status                  string           `json:"status,omitempty"`
	ErrorKind               string           `json:"errorKind,omitempty"`
	StartedAt               time.Time        `json:"startedAt,omitempty"`
	FinishedAt              time.Time        `json:"finishedAt,omitempty"`
	DurationMs              int64            `json:"durationMs,omitempty"`
	TotalRequests           int              `json:"totalRequests,omitempty"`
	SuccessCount            int              `json:"successCount,omitempty"`
	FailureCount            int              `json:"failureCount,omitempty"`
	SuccessRate             float64          `json:"successRate,omitempty"`
	StatusCodes             map[int]int      `json:"statusCodes,omitempty"`
	FailureCategories       map[string]int   `json:"failureCategories,omitempty"`
	FailureReasons          map[string]int   `json:"failureReasons,omitempty"`
	MinMs                   int64            `json:"minMs,omitempty"`
	MaxMs                   int64            `json:"maxMs,omitempty"`
	AvgMs                   float64          `json:"avgMs,omitempty"`
	P50Ms                   int64            `json:"p50Ms,omitempty"`
	P90Ms                   int64            `json:"p90Ms,omitempty"`
	P99Ms                   int64            `json:"p99Ms,omitempty"`
	DetailRecorded          int              `json:"detailRecorded,omitempty"`
	DetailNotRecorded       int              `json:"detailNotRecorded,omitempty"`
	DetailCleared           int              `json:"detailCleared,omitempty"`
	BodyState               BodyState        `json:"bodyState,omitempty"`
	BodiesEnabled           bool             `json:"bodiesEnabled,omitempty"`
	ExpectedAttachmentKinds []string         `json:"attachmentKinds,omitempty"`
}

// Attachment is one message-body payload stored separately from its summary.
type Attachment struct {
	ID        string
	Kind      string
	CreatedAt time.Time
	Data      []byte
	Truncated bool
}

// MissingAttachment explains why an expected attachment is unavailable.
type MissingAttachment struct {
	Kind   string
	Reason string
}

// Record is a summary plus its available attachments.
type Record struct {
	Summary
	Attachments        []Attachment
	MissingAttachments []MissingAttachment
}

// Options controls limits, clock, and the file replacement hook.
type Options struct {
	DebugLimit int
	LoadLimit  int
	BodyBudget int64
	Now        func() time.Time
	Replace    func(oldPath, newPath string) error
}

// Store is a single-writer local history profile.
type Store struct {
	mu      sync.Mutex
	path    string
	opts    Options
	profile profile
}

type profile struct {
	Version     int                `json:"version"`
	Records     []Record           `json:"records"`
	Attachments []storedAttachment `json:"attachments"`
}

type storedAttachment struct {
	ID        string    `json:"id"`
	RecordID  string    `json:"recordId"`
	Kind      string    `json:"kind"`
	CreatedAt time.Time `json:"createdAt"`
	Data      []byte    `json:"data"`
	Truncated bool      `json:"truncated,omitempty"`
}

// OpenWithOptions opens or creates a history profile.
func OpenWithOptions(path string, opts Options) (*Store, error) {
	if path == "" {
		return nil, errors.New("history path is empty")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Replace == nil {
		opts.Replace = os.Rename
	}
	if opts.DebugLimit <= 0 {
		opts.DebugLimit = DefaultDebugLimit
	}
	if opts.LoadLimit <= 0 {
		opts.LoadLimit = DefaultLoadLimit
	}
	if opts.BodyBudget <= 0 {
		opts.BodyBudget = DefaultBodyBudget
	}

	store := &Store{path: path, opts: opts, profile: profile{Version: profileVersion}}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return store, nil
		}
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return store, nil
	}
	if err := json.Unmarshal(data, &store.profile); err != nil {
		return nil, fmt.Errorf("invalid history profile: %w", err)
	}
	if store.profile.Version != profileVersion {
		return nil, fmt.Errorf("unsupported history version %d", store.profile.Version)
	}
	return store, nil
}

// Append stores one record and its attachments.
func (s *Store) Append(record Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if record.ID == "" {
		return errors.New("history record id is empty")
	}
	if record.WorkspaceID == "" {
		return errors.New("history workspace id is empty")
	}
	if record.Kind != KindDebug && record.Kind != KindLoad {
		return fmt.Errorf("unsupported history kind %q", record.Kind)
	}
	for _, existing := range s.profile.Records {
		if existing.WorkspaceID == record.WorkspaceID && existing.ID == record.ID {
			return fmt.Errorf("duplicate history record id %q", record.ID)
		}
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = s.opts.Now()
	}
	if record.StartedAt.IsZero() {
		record.StartedAt = record.CreatedAt
	}
	if record.BodyState == "" {
		if len(record.Attachments) > 0 {
			record.BodyState = BodiesAvailable
		} else {
			record.BodyState = BodiesNone
		}
	}
	record.Summary = cloneSummary(record.Summary)

	previous := cloneProfile(s.profile)
	stored := make([]storedAttachment, 0, len(record.Attachments))
	for _, attachment := range record.Attachments {
		if attachment.ID == "" {
			attachment.ID = NewID()
		}
		if attachment.CreatedAt.IsZero() {
			attachment.CreatedAt = record.CreatedAt
		}
		stored = append(stored, storedAttachment{
			ID:        attachment.ID,
			RecordID:  record.ID,
			Kind:      attachment.Kind,
			CreatedAt: attachment.CreatedAt,
			Data:      attachment.Data,
			Truncated: attachment.Truncated,
		})
	}
	record.Attachments = nil
	record.MissingAttachments = nil
	s.profile.Records = append(s.profile.Records, record)
	s.profile.Attachments = append(s.profile.Attachments, stored...)
	s.applyRetentionLocked()

	if err := s.persistLocked(); err != nil {
		s.profile = previous
		return err
	}
	return nil
}

// List returns summaries for a workspace and kind, newest first.
func (s *Store) List(workspaceID string, kind Kind) ([]Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	summaries := make([]Summary, 0)
	for _, record := range s.profile.Records {
		if record.WorkspaceID != workspaceID {
			continue
		}
		if kind != "" && record.Kind != kind {
			continue
		}
		summaries = append(summaries, cloneSummary(record.Summary))
	}
	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].CreatedAt.Equal(summaries[j].CreatedAt) {
			return summaries[i].ID < summaries[j].ID
		}
		return summaries[i].CreatedAt.After(summaries[j].CreatedAt)
	})
	return summaries, nil
}

// Get returns one record with its available attachments.
func (s *Store) Get(workspaceID, recordID string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := s.findRecordLocked(workspaceID, recordID)
	if index < 0 {
		return Record{}, ErrNotFound
	}
	record := s.profile.Records[index]
	result := Record{Summary: cloneSummary(record.Summary)}
	available := make(map[string]bool)
	for _, attachment := range s.profile.Attachments {
		if attachment.RecordID != record.ID {
			continue
		}
		result.Attachments = append(result.Attachments, Attachment{
			ID:        attachment.ID,
			Kind:      attachment.Kind,
			CreatedAt: attachment.CreatedAt,
			Data:      append([]byte(nil), attachment.Data...),
			Truncated: attachment.Truncated,
		})
		available[attachment.Kind] = true
	}
	reason := unavailableReason(record)
	for _, kind := range record.ExpectedAttachmentKinds {
		if !available[kind] {
			result.MissingAttachments = append(result.MissingAttachments, MissingAttachment{Kind: kind, Reason: reason})
		}
	}
	return result, nil
}

// Clear removes message bodies or entire records for a workspace.
func (s *Store) Clear(workspaceID string, scope ClearScope) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if scope != ClearBodies && scope != ClearAll {
		return fmt.Errorf("unsupported clear scope %q", scope)
	}
	previous := cloneProfile(s.profile)
	recordIDs := make(map[string]bool)
	for _, record := range s.profile.Records {
		if record.WorkspaceID == workspaceID {
			recordIDs[record.ID] = true
		}
	}

	switch scope {
	case ClearBodies:
		kept := s.profile.Attachments[:0]
		for _, attachment := range s.profile.Attachments {
			if !recordIDs[attachment.RecordID] {
				kept = append(kept, attachment)
			}
		}
		s.profile.Attachments = kept
		for i := range s.profile.Records {
			record := &s.profile.Records[i]
			if record.WorkspaceID != workspaceID {
				continue
			}
			if record.Kind == KindLoad {
				record.DetailCleared += record.DetailRecorded
				record.DetailRecorded = 0
			}
			if record.BodyState == BodiesAvailable {
				record.BodyState = BodiesCleared
			}
		}
	case ClearAll:
		keptRecords := s.profile.Records[:0]
		for _, record := range s.profile.Records {
			if record.WorkspaceID != workspaceID {
				keptRecords = append(keptRecords, record)
			}
		}
		s.profile.Records = keptRecords
		keptAttachments := s.profile.Attachments[:0]
		for _, attachment := range s.profile.Attachments {
			if !recordIDs[attachment.RecordID] {
				keptAttachments = append(keptAttachments, attachment)
			}
		}
		s.profile.Attachments = keptAttachments
	}
	s.removeOrphanAttachmentsLocked()

	if err := s.persistLocked(); err != nil {
		s.profile = previous
		return err
	}
	return nil
}

func (s *Store) findRecordLocked(workspaceID, recordID string) int {
	for i := range s.profile.Records {
		record := &s.profile.Records[i]
		if record.WorkspaceID == workspaceID && record.ID == recordID {
			return i
		}
	}
	return -1
}

func (s *Store) persistLocked() error {
	data, err := json.MarshalIndent(s.profile, "", "  ")
	if err != nil {
		return fmt.Errorf("encode history: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(s.path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary history: %w", err)
	}
	tempName := temp.Name()
	cleanup := func() {
		temp.Close()
		os.Remove(tempName)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temporary history: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temporary history: %w", err)
	}
	if err := temp.Close(); err != nil {
		os.Remove(tempName)
		return fmt.Errorf("close temporary history: %w", err)
	}
	if err := os.Chmod(tempName, 0o644); err != nil {
		os.Remove(tempName)
		return fmt.Errorf("set history permissions: %w", err)
	}
	if err := s.opts.Replace(tempName, s.path); err != nil {
		os.Remove(tempName)
		return fmt.Errorf("replace history: %w", err)
	}
	return nil
}

func unavailableReason(record Record) string {
	switch {
	case record.BodyState == BodiesNotRetained:
		return string(BodiesNotRetained)
	case record.BodyState == BodiesCleared:
		return string(BodiesCleared)
	case record.DetailCleared > 0:
		return string(BodiesCleared)
	case record.DetailNotRecorded > 0 && record.DetailRecorded == 0:
		return "not_recorded"
	default:
		return "unavailable"
	}
}

func cloneSummary(source Summary) Summary {
	cloned := source
	cloned.Targets = append([]string(nil), source.Targets...)
	cloned.ExpectedAttachmentKinds = append([]string(nil), source.ExpectedAttachmentKinds...)
	if source.StatusCodes != nil {
		cloned.StatusCodes = make(map[int]int, len(source.StatusCodes))
		for key, value := range source.StatusCodes {
			cloned.StatusCodes[key] = value
		}
	}
	if source.FailureCategories != nil {
		cloned.FailureCategories = make(map[string]int, len(source.FailureCategories))
		for key, value := range source.FailureCategories {
			cloned.FailureCategories[key] = value
		}
	}
	if source.FailureReasons != nil {
		cloned.FailureReasons = make(map[string]int, len(source.FailureReasons))
		for key, value := range source.FailureReasons {
			cloned.FailureReasons[key] = value
		}
	}
	return cloned
}

func cloneProfile(source profile) profile {
	cloned := profile{Version: source.Version}
	cloned.Records = make([]Record, len(source.Records))
	for i, record := range source.Records {
		cloned.Records[i] = Record{Summary: cloneSummary(record.Summary)}
	}
	cloned.Attachments = make([]storedAttachment, len(source.Attachments))
	copy(cloned.Attachments, source.Attachments)
	return cloned
}

// NewID returns a random history record or attachment identifier.
func NewID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}
