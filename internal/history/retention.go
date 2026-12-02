package history

import "sort"

func (s *Store) applyRetentionLocked() {
	s.evictBodiesLocked()
	s.evictSummariesLocked(KindDebug, s.opts.DebugLimit)
	s.evictSummariesLocked(KindLoad, s.opts.LoadLimit)
	s.removeOrphanAttachmentsLocked()
	s.evictBodiesLocked()
}

func (s *Store) bodyBytesLocked() int64 {
	var total int64
	for _, attachment := range s.profile.Attachments {
		total += int64(len(attachment.Data))
	}
	return total
}

func (s *Store) evictBodiesLocked() {
	for s.bodyBytesLocked() > s.opts.BodyBudget {
		index := s.oldestAttachmentIndexLocked()
		if index < 0 {
			return
		}
		attachment := s.profile.Attachments[index]
		s.profile.Attachments = append(s.profile.Attachments[:index], s.profile.Attachments[index+1:]...)
		recordIndex := s.findRecordByIDLocked(attachment.RecordID)
		if recordIndex < 0 {
			continue
		}
		record := &s.profile.Records[recordIndex]
		if record.Kind == KindLoad {
			if record.DetailRecorded > 0 {
				record.DetailRecorded--
				record.DetailCleared++
			}
		}
		if record.BodyState == BodiesAvailable {
			record.BodyState = BodiesCleared
		}
	}
}

func (s *Store) oldestAttachmentIndexLocked() int {
	if len(s.profile.Attachments) == 0 {
		return -1
	}
	best := 0
	for i := 1; i < len(s.profile.Attachments); i++ {
		current := s.profile.Attachments[i]
		oldest := s.profile.Attachments[best]
		if current.CreatedAt.Before(oldest.CreatedAt) ||
			(current.CreatedAt.Equal(oldest.CreatedAt) && attachmentLess(current, oldest)) {
			best = i
		}
	}
	return best
}

func attachmentLess(first, second storedAttachment) bool {
	if first.RecordID != second.RecordID {
		return first.RecordID < second.RecordID
	}
	return first.ID < second.ID
}

func (s *Store) evictSummariesLocked(kind Kind, limit int) {
	if limit <= 0 {
		return
	}
	for s.countKindLocked(kind) > limit {
		index := s.oldestRecordIndexLocked(kind)
		if index < 0 {
			return
		}
		recordID := s.profile.Records[index].ID
		s.profile.Records = append(s.profile.Records[:index], s.profile.Records[index+1:]...)
		kept := s.profile.Attachments[:0]
		for _, attachment := range s.profile.Attachments {
			if attachment.RecordID != recordID {
				kept = append(kept, attachment)
			}
		}
		s.profile.Attachments = kept
	}
}

func (s *Store) countKindLocked(kind Kind) int {
	count := 0
	for _, record := range s.profile.Records {
		if record.Kind == kind {
			count++
		}
	}
	return count
}

func (s *Store) oldestRecordIndexLocked(kind Kind) int {
	index := -1
	for i := range s.profile.Records {
		record := s.profile.Records[i]
		if record.Kind != kind {
			continue
		}
		if index < 0 {
			index = i
			continue
		}
		oldest := s.profile.Records[index]
		if record.CreatedAt.Before(oldest.CreatedAt) ||
			(record.CreatedAt.Equal(oldest.CreatedAt) && record.ID < oldest.ID) {
			index = i
		}
	}
	return index
}

func (s *Store) findRecordByIDLocked(recordID string) int {
	for i := range s.profile.Records {
		if s.profile.Records[i].ID == recordID {
			return i
		}
	}
	return -1
}

func (s *Store) removeOrphanAttachmentsLocked() {
	recordIDs := make(map[string]bool, len(s.profile.Records))
	for _, record := range s.profile.Records {
		recordIDs[record.ID] = true
	}
	kept := s.profile.Attachments[:0]
	for _, attachment := range s.profile.Attachments {
		if recordIDs[attachment.RecordID] {
			kept = append(kept, attachment)
		}
	}
	s.profile.Attachments = kept
}

func sortAttachmentsByTime(attachments []storedAttachment) {
	sort.Slice(attachments, func(i, j int) bool {
		if attachments[i].CreatedAt.Equal(attachments[j].CreatedAt) {
			return attachmentLess(attachments[i], attachments[j])
		}
		return attachments[i].CreatedAt.Before(attachments[j].CreatedAt)
	})
}
