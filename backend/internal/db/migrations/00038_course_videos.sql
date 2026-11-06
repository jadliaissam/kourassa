-- Video items (M2-T05): a video from YouTube, Vimeo or Google Drive, shown in
-- a sandboxed iframe. The API turns the URL a professor pastes into the
-- provider's embed URL (YouTube through youtube-nocookie.com) and stores
-- that; the database keeps a video's URL on those embed hosts, whatever the
-- code does. Which providers are on is the API's VIDEO_PROVIDERS; the web's
-- CSP frame-src (VIDEO_FRAME_SRC) lists their hosts.

-- +goose Up
ALTER TABLE course_items DROP CONSTRAINT course_items_kind_check;
ALTER TABLE course_items ADD CONSTRAINT course_items_kind_check CHECK (kind IN ('page', 'link', 'file', 'video'));
ALTER TABLE course_items DROP CONSTRAINT course_items_check;
ALTER TABLE course_items ADD CONSTRAINT course_items_url_kind_check CHECK ((kind IN ('link', 'video')) = (url IS NOT NULL));
ALTER TABLE course_items ADD CONSTRAINT course_items_video_check CHECK (kind <> 'video' OR url ~
  '^https://(www\.youtube-nocookie\.com/embed/[A-Za-z0-9_-]{11}|player\.vimeo\.com/video/[0-9]+(\?h=[0-9a-f]+)?|drive\.google\.com/file/d/[A-Za-z0-9_-]+/preview)$');

-- +goose Down
ALTER TABLE course_items DROP CONSTRAINT course_items_video_check;
ALTER TABLE course_items DROP CONSTRAINT course_items_url_kind_check;
ALTER TABLE course_items ADD CONSTRAINT course_items_check CHECK ((kind = 'link') = (url IS NOT NULL));
ALTER TABLE course_items DROP CONSTRAINT course_items_kind_check;
ALTER TABLE course_items ADD CONSTRAINT course_items_kind_check CHECK (kind IN ('page', 'link', 'file'));
