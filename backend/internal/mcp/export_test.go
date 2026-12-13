package mcp

import "time"

// SetTimings shortens a synchronous task tool's limit, tasks/result's wait
// and questions_generate's polling (tests).
func (s *Service) SetTimings(sync, wait, aiPoll time.Duration) {
	s.syncLimit, s.taskWait, s.aiPoll = sync, wait, aiPoll
}

// SetTaskDefer sets how long a task waits behind the professor's running
// ones (tests).
func (s *Service) SetTaskDefer(d time.Duration) { s.taskDefer = d }

// SetHook sets the function run at named points of a task's run ("seal",
// "generation_started") (tests).
func (s *Service) SetHook(h func(point string)) { s.hook = h }
