-- The professor's global search (UX1-T02s, docs/specs/search.md). Every query
-- takes the folded query as @q (app_fold, migration 00120: the same folding as
-- the columns) and the caller's own org and account; each starts from the
-- caller's own classes, or own courses for materials. Rank: 0 prefix, 1 word
-- prefix, 2 substring (app_match_rank); at most 5 rows a kind.

-- Students: active members of the caller's classes, active accounts only. One
-- row a student (the class chosen: not archived first, then the latest join).
-- Both name versions are matched, the better rank kept (N-T03s); alt_name is
-- the version not shown (app_alt_name, 00159).
-- name: SearchStudents :many
WITH s AS (SELECT app_fold(@q::text) AS q), hits AS (
  SELECT DISTINCT ON (a.id)
    m.id AS member_id, c.id AS class_id, c.title AS class_title, (c.archived_at IS NOT NULL)::boolean AS class_archived,
    app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name,
    a.email, p.institutional_id,
    least(app_match_rank(app_fold(a.display_name), s.q), app_match_rank(app_fold(a.display_name_ar), s.q),
          app_match_rank(app_fold(a.email), s.q), app_match_rank(app_fold(p.institutional_id), s.q))::integer AS rank
  FROM s
  JOIN classes c ON c.owner_id = @owner_id AND c.org_id = @org_id
  JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.status = 'active'
  JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.kind = 'student' AND a.status = 'active'
  LEFT JOIN student_profiles p ON p.account_id = a.id AND p.org_id = a.org_id
  WHERE app_match_rank(app_fold(a.display_name), s.q) IS NOT NULL
     OR app_match_rank(app_fold(a.display_name_ar), s.q) IS NOT NULL
     OR app_match_rank(app_fold(a.email), s.q) IS NOT NULL
     OR app_match_rank(app_fold(p.institutional_id), s.q) IS NOT NULL
  ORDER BY a.id, (c.archived_at IS NOT NULL), m.joined_at DESC, m.id
)
SELECT member_id, class_id, class_title, class_archived, display_name, alt_name, email, institutional_id, rank
FROM hits
ORDER BY rank, lower(display_name), member_id
LIMIT 5;

-- The length of the folded query, in code points: a text of only marks,
-- tatweels or zero-width characters folds to nothing and is refused.
-- name: FoldedQueryLength :one
SELECT char_length(app_fold(@q::text))::integer;

-- Assignments (an assessment of kind manual with an assignments row) and
-- quizzes (kind quiz) of the caller's classes, drafts included. The state is
-- the one the class's list shows: an assignment's own (assignments.state; the
-- assessment's stays draft), a quiz's stored state with its window (the
-- caller applies quizzes.Effective).
-- name: SearchAssessments :many
WITH s AS (SELECT app_fold(@q::text) AS q)
SELECT a.id, a.title, coalesce(g.state, a.state)::text AS state, a.opens_at, a.closes_at,
       c.id AS class_id, c.title AS class_title, (c.archived_at IS NOT NULL)::boolean AS class_archived,
       app_match_rank(app_fold(a.title), s.q)::integer AS rank
FROM s
JOIN classes c ON c.owner_id = @owner_id AND c.org_id = @org_id
JOIN assessments a ON a.class_id = c.id AND a.org_id = c.org_id AND a.kind = @kind::text
LEFT JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id
WHERE app_match_rank(app_fold(a.title), s.q) IS NOT NULL
  AND (@kind::text = 'quiz' OR g.assessment_id IS NOT NULL)
ORDER BY rank, (c.archived_at IS NOT NULL), a.created_at DESC, a.id
LIMIT 5;

-- name: SearchLabs :many
WITH s AS (SELECT app_fold(@q::text) AS q)
SELECT l.id, l.title, l.kind, l.state, c.id AS class_id, c.title AS class_title, (c.archived_at IS NOT NULL)::boolean AS class_archived,
       app_match_rank(app_fold(l.title), s.q)::integer AS rank
FROM s
JOIN classes c ON c.owner_id = @owner_id AND c.org_id = @org_id
JOIN labs l ON l.class_id = c.id AND l.org_id = c.org_id
WHERE app_match_rank(app_fold(l.title), s.q) IS NOT NULL
ORDER BY rank, (c.archived_at IS NOT NULL), l.created_at DESC, l.id
LIMIT 5;

-- name: SearchClasses :many
WITH s AS (SELECT app_fold(@q::text) AS q)
SELECT c.id, c.title, (c.archived_at IS NOT NULL)::boolean AS archived, co.title AS course_title,
       app_match_rank(app_fold(c.title), s.q)::integer AS rank
FROM s
JOIN classes c ON c.owner_id = @owner_id AND c.org_id = @org_id
LEFT JOIN courses co ON co.id = c.course_id AND co.owner_id = @owner_id
WHERE app_match_rank(app_fold(c.title), s.q) IS NOT NULL
ORDER BY rank, (c.archived_at IS NOT NULL), c.created_at DESC, c.id
LIMIT 5;

-- Materials: items of the caller's own courses of kind page, link or video
-- (a file item's title can be the uploaded file's name: left out). A course
-- shared with the caller is not theirs (collaborator policies would show it,
-- the owner filter does not).
-- name: SearchMaterials :many
WITH s AS (SELECT app_fold(@q::text) AS q)
SELECT i.id, i.title, i.kind, i.course_id, co.title AS course_title, i.section_id, sec.title AS section_title,
       app_match_rank(app_fold(i.title), s.q)::integer AS rank
FROM s
JOIN course_items i ON i.owner_id = @owner_id
JOIN courses co ON co.id = i.course_id AND co.owner_id = @owner_id
JOIN course_sections sec ON sec.id = i.section_id AND sec.course_id = i.course_id AND sec.owner_id = @owner_id
WHERE i.kind IN ('page', 'link', 'video') AND app_match_rank(app_fold(i.title), s.q) IS NOT NULL
ORDER BY rank, i.updated_at DESC, i.id
LIMIT 5;
