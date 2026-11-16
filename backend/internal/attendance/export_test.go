package attendance

import "github.com/google/uuid"

// SetBeforeTimetableClass sets the hook run before each class's timetable
// transaction (a change between the sweeper's batch and the class's lock).
func (s *Service) SetBeforeTimetableClass(f func(class uuid.UUID)) { s.beforeTimetableClass = f }
