package pipelines

import "time"

// SetNowForTest replaces the wall-clock source for external tests.
func (s *MultiTitleSink) SetNowForTest(now func() time.Time) { s.nowFn = now }
