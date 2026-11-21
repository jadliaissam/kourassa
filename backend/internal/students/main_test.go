package students_test

// Tests of the students list and its bulk actions (UX4-T01s,
// docs/specs/class-members.md "The students list"), against the database:
//   students_test.go   the read: figures against the screens they summarise
//                      (attendance statistics and the overview, the gradebook,
//                      the at-risk rules, the participation totals), filters,
//                      counts, sorts, keyset pages, bad parameters, bounds
//   bulk_test.go       each bulk action: success, refusals, limits, audits,
//                      the callers matrix, a read-only class, impersonation
//   plans_test.go      EXPLAIN of the real queries as the application role

import (
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }
