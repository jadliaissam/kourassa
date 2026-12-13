package mcp

import "time"

// SetTimings shortens a synchronous task tool's limit, tasks/result's wait
// and questions_generate's polling (tests).
func (s *Service) SetTimings(sync, wait, aiPoll time.Duration) {
	s.syncLimit, s.taskWait, s.aiPoll = sync, wait, aiPoll
}
