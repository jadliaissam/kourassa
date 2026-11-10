-- Grade categories and the class grading rules (M3-T04). Every query names
-- org_id; the class is checked as the actor's own before (classes.Owned).

-- name: ListGradeCategories :many
SELECT id, name, weight::float8 AS weight, position, updated_at
FROM grade_categories
WHERE class_id = @class_id AND org_id = @org_id
ORDER BY position, id
LIMIT 50;

-- name: CountGradeCategories :one
SELECT count(*)::integer FROM grade_categories WHERE class_id = @class_id AND org_id = @org_id;

-- name: GradeCategoryIDs :many
SELECT id FROM grade_categories WHERE class_id = @class_id AND org_id = @org_id ORDER BY position, id;

-- Another category of the class with this name, whatever the case.
-- name: GradeCategoryNameTaken :one
SELECT EXISTS (
  SELECT 1 FROM grade_categories
  WHERE class_id = @class_id AND org_id = @org_id AND lower(name) = lower(@name::text) AND id <> @except_id);

-- name: CreateGradeCategory :exec
INSERT INTO grade_categories (id, org_id, class_id, name, weight, position)
VALUES (@id, @org_id, @class_id, @name, (@weight::float8)::numeric(6,2), @position);

-- name: UpdateGradeCategory :execrows
UPDATE grade_categories SET name = @name, weight = (@weight::float8)::numeric(6,2), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id
  AND (name <> @name OR weight <> (@weight::float8)::numeric(6,2));

-- name: GetGradeCategoryForUpdate :one
SELECT id, name, weight::float8 AS weight, position FROM grade_categories
WHERE id = @id AND class_id = @class_id AND org_id = @org_id FOR UPDATE;

-- name: ReorderGradeCategories :execrows
UPDATE grade_categories g SET position = o.ord - 1, updated_at = now()
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
WHERE g.id = o.id AND g.class_id = @class_id AND g.org_id = @org_id AND g.position <> o.ord - 1;

-- name: DeleteGradeCategory :execrows
DELETE FROM grade_categories WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: CloseGradeCategoryGap :exec
UPDATE grade_categories SET position = position - 1
WHERE class_id = @class_id AND org_id = @org_id AND position > @position;

-- The class's grading rules (M3-T04): the owner's class.
-- name: SetClassGrading :one
UPDATE classes SET grade_release = @grade_release, grading_config = @grading_config, updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;
