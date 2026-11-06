package courses

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Video providers (M2-T05): VIDEO_PROVIDERS lists which are on.
const (
	ProviderYouTube = "youtube"
	ProviderVimeo   = "vimeo"
	ProviderDrive   = "drive"
)

// AllProviders is every provider the API knows, the default of VIDEO_PROVIDERS.
var AllProviders = []string{ProviderYouTube, ProviderVimeo, ProviderDrive}

var (
	youtubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	vimeoID   = regexp.MustCompile(`^[0-9]{1,12}$`)
	vimeoHash = regexp.MustCompile(`^[0-9a-f]{6,20}$`)
	driveID   = regexp.MustCompile(`^[A-Za-z0-9_-]{10,100}$`)
)

// EmbedURL turns a video URL a professor pastes (a watch page, a short
// link, an embed URL) into the provider's embed URL, when the provider is in
// providers: YouTube through youtube-nocookie.com, Vimeo's player (an
// unlisted video's hash kept), a Drive file's preview. ok is false for
// anything else: another host, a provider that is off, a malformed id.
func EmbedURL(raw string, providers []string) (embed string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	host = strings.TrimPrefix(host, "m.")
	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	on := func(p string) bool { return slices.Contains(providers, p) }
	switch {
	case on(ProviderYouTube) && (host == "youtube.com" || host == "youtube-nocookie.com" || host == "youtu.be"):
		id := ""
		switch {
		case host == "youtu.be" && len(parts) == 1:
			id = parts[0]
		case len(parts) == 1 && parts[0] == "watch":
			id = u.Query().Get("v")
		case len(parts) == 2 && (parts[0] == "embed" || parts[0] == "shorts" || parts[0] == "live"):
			id = parts[1]
		}
		if youtubeID.MatchString(id) {
			return "https://www.youtube-nocookie.com/embed/" + id, true
		}
	case on(ProviderVimeo) && (host == "vimeo.com" || host == "player.vimeo.com"):
		id, hash := "", u.Query().Get("h")
		switch {
		case host == "player.vimeo.com" && len(parts) == 2 && parts[0] == "video":
			id = parts[1]
		case host == "vimeo.com" && len(parts) == 1:
			id = parts[0]
		case host == "vimeo.com" && len(parts) == 2 && vimeoID.MatchString(parts[0]):
			id, hash = parts[0], parts[1] // vimeo.com/{id}/{hash}: an unlisted video
		}
		if vimeoID.MatchString(id) {
			if hash != "" {
				if !vimeoHash.MatchString(hash) {
					return "", false
				}
				return "https://player.vimeo.com/video/" + id + "?h=" + hash, true
			}
			return "https://player.vimeo.com/video/" + id, true
		}
	case on(ProviderDrive) && host == "drive.google.com":
		// drive.google.com/file/d/{id}/view (or /preview, /edit), or open?id={id}.
		id := ""
		if len(parts) >= 3 && parts[0] == "file" && parts[1] == "d" {
			id = parts[2]
		} else if len(parts) == 1 && parts[0] == "open" {
			id = u.Query().Get("id")
		}
		if driveID.MatchString(id) {
			return "https://drive.google.com/file/d/" + id + "/preview", true
		}
	}
	return "", false
}
